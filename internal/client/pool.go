package client

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	frpclient "github.com/fatedier/frp/client"
	"github.com/fatedier/frp/pkg/config/source"
	"github.com/fatedier/frp/pkg/config/types"
	v1 "github.com/fatedier/frp/pkg/config/v1"

	"mofrp/pkg/protocol"
)

type TokenFetcher func(nodeID uint) (*protocol.ReqConnectTokenResp, error)

type nodeRuntime struct {
	nodeID uint
	cancel context.CancelFunc

	mu      sync.Mutex
	tunnels []protocol.TunnelSpec
	svr     *frpclient.Service
	userKey string
	lastErr string
}

// TunnelPool manages independent in-memory frp/client.Service instances per target NodeID.
// Zero configuration files are ever written to disk.
type TunnelPool struct {
	fetchToken TokenFetcher
	logs       *LogBuffer

	mu       sync.Mutex
	runtimes map[uint]*nodeRuntime
	allSpecs map[uint]protocol.TunnelSpec
	paused   bool
}

func NewTunnelPool(fetchToken TokenFetcher, logs *LogBuffer) *TunnelPool {
	return &TunnelPool{
		fetchToken: fetchToken,
		logs:       logs,
		runtimes:   make(map[uint]*nodeRuntime),
		allSpecs:   make(map[uint]protocol.TunnelSpec),
	}
}

func (p *TunnelPool) SetPaused(paused bool) {
	p.mu.Lock()
	p.paused = paused
	if paused {
		for nid, rt := range p.runtimes {
			rt.stop()
			delete(p.runtimes, nid)
		}
		p.mu.Unlock()
		p.logs.Append("info", "All tunnels paused by user")
		return
	}
	specs := make([]protocol.TunnelSpec, 0, len(p.allSpecs))
	for _, s := range p.allSpecs {
		specs = append(specs, s)
	}
	p.mu.Unlock()
	p.logs.Append("info", "Resuming tunnels...")
	p.ApplyTunnels(specs)
}

func (p *TunnelPool) IsPaused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

// ApplyTunnels reconciles desired tunnels across nodes using UpdateAllConfigurer in memory.
func (p *TunnelPool) ApplyTunnels(specs []protocol.TunnelSpec) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.allSpecs = make(map[uint]protocol.TunnelSpec, len(specs))
	byNode := make(map[uint][]protocol.TunnelSpec)
	for _, s := range specs {
		p.allSpecs[s.ID] = s
		if s.Enabled {
			byNode[s.NodeID] = append(byNode[s.NodeID], s)
		}
	}

	if p.paused {
		for nid, rt := range p.runtimes {
			rt.stop()
			delete(p.runtimes, nid)
		}
		return
	}

	// Stop runtimes for nodes that no longer have enabled tunnels
	for nid, rt := range p.runtimes {
		if len(byNode[nid]) == 0 {
			p.logs.Append("info", "Stopping frp runtime for node#%d (no active tunnels)", nid)
			rt.stop()
			delete(p.runtimes, nid)
		}
	}

	// Create or hot-update runtimes per active node
	for nid, nodeTunnels := range byNode {
		if rt, exists := p.runtimes[nid]; exists {
			rt.updateTunnels(nodeTunnels, p.logs)
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			rt := &nodeRuntime{
				nodeID:  nid,
				cancel:  cancel,
				tunnels: append([]protocol.TunnelSpec(nil), nodeTunnels...),
			}
			p.runtimes[nid] = rt
			go p.runNodeLoop(ctx, rt)
		}
	}
}

func (p *TunnelPool) StopAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for nid, rt := range p.runtimes {
		rt.stop()
		delete(p.runtimes, nid)
	}
}

func (p *TunnelPool) SnapshotTunnels() []protocol.TunnelSpec {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]protocol.TunnelSpec, 0, len(p.allSpecs))
	for _, s := range p.allSpecs {
		out = append(out, s)
	}
	return out
}

func (p *TunnelPool) SnapshotStatuses() []protocol.TunnelRuntimeStatus {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := make([]protocol.TunnelRuntimeStatus, 0, len(p.allSpecs))
	for _, spec := range p.allSpecs {
		st := protocol.TunnelRuntimeStatus{
			TunnelID:  spec.ID,
			ProxyName: spec.ProxyName,
			Status:    "stopped",
		}
		if p.paused || !spec.Enabled {
			out = append(out, st)
			continue
		}
		rt, ok := p.runtimes[spec.NodeID]
		if !ok {
			out = append(out, st)
			continue
		}
		rt.mu.Lock()
		if rt.svr != nil {
			// frp v0.72+ indexes proxies in client/proxy.Manager by base config Name (spec.ProxyName),
			// stripping "<user>." before updating status. Fall back to prefixed name for safety.
			ps, found := rt.svr.StatusExporter().GetProxyStatus(spec.ProxyName)
			if (!found || ps == nil) && rt.userKey != "" {
				ps, found = rt.svr.StatusExporter().GetProxyStatus(rt.userKey + "." + spec.ProxyName)
			}
			if found && ps != nil {
				switch ps.Phase {
				case "running":
					st.Status = "running"
				case "start error", "check failed":
					st.Status = "error"
					st.Error = ps.Err
				default:
					st.Status = "connecting"
					if ps.Err != "" {
						st.Error = ps.Err
					} else if rt.lastErr != "" {
						st.Status = "error"
						st.Error = rt.lastErr
					}
				}
			} else if rt.lastErr != "" {
				st.Status = "error"
				st.Error = rt.lastErr
			} else {
				st.Status = "connecting"
			}
		} else {
			if rt.lastErr != "" {
				st.Status = "error"
				st.Error = rt.lastErr
			} else {
				st.Status = "connecting"
			}
		}
		rt.mu.Unlock()
		out = append(out, st)
	}
	return out
}

// runNodeLoop acquires a fresh 30s one-time token on every connect/reconnect attempt
// and runs frp/client.Service purely in memory.
func (p *TunnelPool) runNodeLoop(ctx context.Context, rt *nodeRuntime) {
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		tok, err := p.fetchToken(rt.nodeID)
		if err != nil {
			rt.setErr(err.Error())
			p.logs.Append("warn", "Node#%d token request failed: %v (retry in %s)", rt.nodeID, err, backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 15*time.Second {
				backoff *= 2
			}
			continue
		}

		rt.mu.Lock()
		tunnelsCopy := append([]protocol.TunnelSpec(nil), rt.tunnels...)
		rt.mu.Unlock()

		proxyCfgs, err := buildProxyConfigurers(tunnelsCopy)
		if err != nil {
			rt.setErr(err.Error())
			p.logs.Append("error", "Node#%d build proxy configs failed: %v", rt.nodeID, err)
			return
		}

		loginFailExit := true
		commonCfg := &v1.ClientCommonConfig{
			ServerAddr:    tok.NodeHost,
			ServerPort:    tok.NodeBindPort,
			User:          tok.UserKey,
			LoginFailExit: &loginFailExit,
			Auth: v1.AuthClientConfig{
				Method: v1.AuthMethodToken,
				Token:  tok.SharedToken,
			},
			Metadatas: map[string]string{
				"conn_token": tok.ConnToken,
			},
		}
		if err := commonCfg.Complete(); err != nil {
			rt.setErr(err.Error())
			p.logs.Append("error", "Node#%d complete common config failed: %v", rt.nodeID, err)
			return
		}

		cfgSrc := source.NewConfigSource()
		if err := cfgSrc.ReplaceAll(proxyCfgs, nil); err != nil {
			rt.setErr(err.Error())
			p.logs.Append("error", "Node#%d load in-memory config source failed: %v", rt.nodeID, err)
			return
		}
		agg := source.NewAggregator(cfgSrc)

		var dialCount atomic.Int64
		connectorCreator := func(dialCtx context.Context, cfg *v1.ClientCommonConfig) frpclient.Connector {
			if dialCount.Add(1) > 1 {
				freshTok, err := p.fetchToken(rt.nodeID)
				if err != nil {
					rt.setErr(err.Error())
					p.logs.Append("warn", "Node#%d reconnect token refresh failed: %v", rt.nodeID, err)
					return errConnector{err: err}
				}
				cfg.ServerAddr = freshTok.NodeHost
				cfg.ServerPort = freshTok.NodeBindPort
				cfg.User = freshTok.UserKey
				cfg.Metadatas = map[string]string{
					"conn_token": freshTok.ConnToken,
				}
				rt.mu.Lock()
				rt.userKey = freshTok.UserKey
				rt.lastErr = ""
				rt.mu.Unlock()
				p.logs.Append("info", "Node#%d refreshed one-time connect token for reconnect", rt.nodeID)
			}
			return &trackingConnector{
				inner: frpclient.NewConnector(dialCtx, cfg),
				rt:    rt,
				logs:  p.logs,
			}
		}

		svr, err := frpclient.NewService(frpclient.ServiceOptions{
			Common:                 commonCfg,
			ConfigSourceAggregator: agg,
			ConnectorCreator:       connectorCreator,
		})
		if err != nil {
			rt.setErr(err.Error())
			p.logs.Append("error", "Node#%d create frp client failed: %v", rt.nodeID, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			continue
		}

		rt.mu.Lock()
		rt.svr = svr
		rt.userKey = tok.UserKey
		rt.lastErr = ""
		rt.mu.Unlock()

		p.logs.Append("info", "Starting in-memory frp/client to node#%d (%s:%d) with %d tunnel(s)",
			rt.nodeID, tok.NodeHost, tok.NodeBindPort, len(proxyCfgs))
		startedAt := time.Now()

		runErr := svr.Run(ctx)
		if time.Since(startedAt) > 10*time.Second {
			backoff = time.Second
		}

		rt.mu.Lock()
		if rt.svr == svr {
			rt.svr = nil
		}
		if runErr != nil && ctx.Err() == nil {
			rt.lastErr = runErr.Error()
		}
		rt.mu.Unlock()

		if ctx.Err() != nil {
			return
		}
		p.logs.Append("warn", "Node#%d frp session ended: %v (reconnecting with fresh token in %s)", rt.nodeID, runErr, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}

func (rt *nodeRuntime) updateTunnels(tunnels []protocol.TunnelSpec, logs *LogBuffer) {
	rt.mu.Lock()
	rt.tunnels = append([]protocol.TunnelSpec(nil), tunnels...)
	svr := rt.svr
	rt.mu.Unlock()

	if svr == nil {
		return
	}
	cfgs, err := buildProxyConfigurers(tunnels)
	if err != nil {
		logs.Append("error", "Node#%d hot-reload config build error: %v", rt.nodeID, err)
		return
	}
	if err := svr.UpdateAllConfigurer(cfgs, nil); err != nil {
		logs.Append("error", "Node#%d hot-reload failed: %v", rt.nodeID, err)
		return
	}
	logs.Append("info", "Hot-reloaded %d tunnel(s) in memory for node#%d (zero disk I/O)", len(cfgs), rt.nodeID)
}

func (rt *nodeRuntime) setErr(msg string) {
	rt.mu.Lock()
	rt.lastErr = msg
	rt.mu.Unlock()
}

func (rt *nodeRuntime) stop() {
	rt.cancel()
	rt.mu.Lock()
	svr := rt.svr
	rt.svr = nil
	rt.mu.Unlock()
	if svr != nil {
		svr.Close()
	}
}

func buildProxyConfigurers(tunnels []protocol.TunnelSpec) ([]v1.ProxyConfigurer, error) {
	out := make([]v1.ProxyConfigurer, 0, len(tunnels))
	for _, t := range tunnels {
		if !t.Enabled {
			continue
		}
		base := v1.ProxyBaseConfig{
			Name: t.ProxyName,
			Type: t.Protocol,
			ProxyBackend: v1.ProxyBackend{
				LocalIP:   t.LocalIP,
				LocalPort: t.LocalPort,
			},
			Transport: v1.ProxyTransport{
				BandwidthLimitMode: "server",
			},
		}
		if bwStr := protocol.MbpsToFrpBandwidth(t.BandwidthLimitMbps); bwStr != "" {
			var q types.BandwidthQuantity
			if err := q.UnmarshalString(bwStr); err == nil {
				base.Transport.BandwidthLimit = q
			}
		}

		var cfg v1.ProxyConfigurer
		switch t.Protocol {
		case "tcp":
			cfg = &v1.TCPProxyConfig{
				ProxyBaseConfig: base,
				RemotePort:      t.RemotePort,
			}
		case "udp":
			cfg = &v1.UDPProxyConfig{
				ProxyBaseConfig: base,
				RemotePort:      t.RemotePort,
			}
		case "http":
			cfg = &v1.HTTPProxyConfig{
				ProxyBaseConfig: base,
				DomainConfig: v1.DomainConfig{
					SubDomain: t.SubDomain,
				},
			}
		case "https":
			if t.NodeAutoHTTPS {
				// Node terminates TLS in-memory on VhostHTTPSPort and proxies decrypted HTTP to frps VhostHTTPPort.
				base.Type = "http"
				cfg = &v1.HTTPProxyConfig{
					ProxyBaseConfig: base,
					DomainConfig: v1.DomainConfig{
						SubDomain: t.SubDomain,
					},
				}
			} else {
				cfg = &v1.HTTPSProxyConfig{
					ProxyBaseConfig: base,
					DomainConfig: v1.DomainConfig{
						SubDomain: t.SubDomain,
					},
				}
			}
		default:
			return nil, fmt.Errorf("unsupported protocol: %s", t.Protocol)
		}
		cfg.Complete()
		out = append(out, cfg)
	}
	return out, nil
}

type errConnector struct {
	err error
}

func (c errConnector) Open() error                { return c.err }
func (c errConnector) Connect() (net.Conn, error) { return nil, c.err }
func (c errConnector) Close() error               { return nil }

type trackingConnector struct {
	inner frpclient.Connector
	rt    *nodeRuntime
	logs  *LogBuffer
}

func (c *trackingConnector) Open() error {
	if err := c.inner.Open(); err != nil {
		c.rt.setErr(err.Error())
		c.logs.Append("warn", "Node#%d dial failed: %v", c.rt.nodeID, err)
		return err
	}
	c.rt.setErr("")
	return nil
}

func (c *trackingConnector) Connect() (net.Conn, error) { return c.inner.Connect() }
func (c *trackingConnector) Close() error               { return c.inner.Close() }

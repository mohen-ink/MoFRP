package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"mofrp/pkg/protocol"
	"mofrp/pkg/version"
)

var NodeVersion = version.Version

type Agent struct {
	MasterURL string
	NodeID    uint
	Secret    string

	bridge  *PluginBridge
	runner  *FrpsRunner
	metrics *SystemMetricsCollector
	Logs    *NodeLogBuffer

	connMu   sync.Mutex
	conn     *websocket.Conn
	writeMu  sync.Mutex
	updating atomic.Bool

	rpcMu   sync.Mutex
	pending map[string]chan protocol.RPCReply
	reqSeq  atomic.Uint64
}

func NewAgent(masterURL string, nodeID uint, secret string) (*Agent, error) {
	a := &Agent{
		MasterURL: strings.TrimRight(masterURL, "/"),
		NodeID:    nodeID,
		Secret:    secret,
		pending:   make(map[string]chan protocol.RPCReply),
		metrics:   NewSystemMetricsCollector(),
		Logs:      DefaultLogBuffer(),
	}
	bridge, err := NewPluginBridge(a)
	if err != nil {
		return nil, err
	}
	a.bridge = bridge
	a.runner = NewFrpsRunner(bridge)
	return a, nil
}

func (a *Agent) Run(ctx context.Context) error {
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	defer func() {
		a.runner.Close()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = a.bridge.Close(shutCtx)
	}()

	// Periodic traffic & heartbeat loop
	go a.metricsLoop(runCtx)

	backoff := time.Second
	for {
		select {
		case <-runCtx.Done():
			return runCtx.Err()
		default:
		}

		err := a.connectAndServe(runCtx, runCancel)
		if runCtx.Err() != nil {
			return runCtx.Err()
		}
		log.Printf("[node] master connection ended: %v (reconnecting in %s)", err, backoff)
		select {
		case <-runCtx.Done():
			return runCtx.Err()
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}

func (a *Agent) buildWSURL() (string, error) {
	raw := a.MasterURL
	switch {
	case strings.HasPrefix(raw, "https://"):
		raw = "wss://" + strings.TrimPrefix(raw, "https://")
	case strings.HasPrefix(raw, "http://"):
		raw = "ws://" + strings.TrimPrefix(raw, "http://")
	case !strings.HasPrefix(raw, "ws://") && !strings.HasPrefix(raw, "wss://"):
		raw = "ws://" + raw
	}
	u, err := url.Parse(raw + "/ws/node")
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("node_id", fmt.Sprintf("%d", a.NodeID))
	q.Set("secret", a.Secret)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (a *Agent) connectAndServe(ctx context.Context, requestRestart func()) error {
	wsURL, err := a.buildWSURL()
	if err != nil {
		return err
	}
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}

	a.connMu.Lock()
	a.conn = conn
	a.connMu.Unlock()

	connDone := make(chan struct{})
	defer close(connDone)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-connDone:
		}
	}()

	defer func() {
		a.connMu.Lock()
		if a.conn == conn {
			a.conn = nil
		}
		a.connMu.Unlock()
		_ = conn.Close()
		a.failAllPending("master connection lost")
	}()

	log.Printf("[node] connected to master %s as node#%d (ver=%s)", a.MasterURL, a.NodeID, version.Version)
	_ = a.SendEvent(protocol.TypeNodeHello, protocol.NodeHelloPayload{
		NodeID:          a.NodeID,
		Version:         version.Version,
		OSArch:          runtime.GOOS + "/" + runtime.GOARCH,
		ProtocolVersion: protocol.ProtocolVersion,
	})

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return err
		}
		switch env.Type {
		case protocol.TypeRPCReply:
			var rep protocol.RPCReply
			if json.Unmarshal(env.Payload, &rep) == nil {
				a.deliverRPC(env.ReqID, rep)
			}
		case protocol.TypeNodeConfigPush:
			var cfg protocol.NodeConfigPayload
			if err := json.Unmarshal(env.Payload, &cfg); err == nil {
				if err := a.runner.ApplyConfig(cfg); err != nil {
					log.Printf("[node] apply pushed frps config failed: %v", err)
				}
				// Immediately report updated frps health & error state to Master
				a.sendHeartbeat()
			}
		case protocol.TypeNodeHTTPSHosts:
			var p protocol.NodeHTTPSHostsPayload
			if err := json.Unmarshal(env.Payload, &p); err == nil {
				a.runner.SetHTTPSRedirectHosts(p.Hosts, p.VhostHTTPSPort)
			}
		case protocol.TypeReqNodeLogs:
			var req protocol.ReqNodeLogsReq
			_ = json.Unmarshal(env.Payload, &req)
			logs := a.Logs.Tail(req.Limit)
			_ = a.replyRPC(env.ReqID, true, "", protocol.ReqNodeLogsResp{Logs: logs})
		case protocol.TypeKickClient:
			var p protocol.KickClientPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				log.Printf("[node] kicking client %s (run_id=%s): %s", p.UserKey, p.RunID, p.Reason)
				a.bridge.MarkClientKicked(p.UserKey, p.RunID)
			}
		case protocol.TypeKickProxy:
			var p protocol.KickProxyPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				log.Printf("[node] kicking proxy %s: %s", p.ProxyName, p.Reason)
				a.bridge.MarkProxyKicked(p.ProxyName)
			}
		case protocol.TypeNodeSelfUpdate:
			var p protocol.NodeSelfUpdatePayload
			if json.Unmarshal(env.Payload, &p) == nil {
				go a.handleSelfUpdate(ctx, p, requestRestart)
			}
		}
	}
}

func (a *Agent) metricsLoop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deltas := a.sendHeartbeat()
			if len(deltas) > 0 {
				_ = a.SendEvent(protocol.TypeTrafficReport, protocol.TrafficReportPayload{
					NodeID:  a.NodeID,
					Proxies: deltas,
				})
			}
		}
	}
}

func (a *Agent) sendHeartbeat() []protocol.ProxyTrafficDelta {
	deltas, totalConns, activeProxies := a.runner.CollectTrafficDeltas()
	frpsStatus, frpsErr := a.runner.HealthStatus()
	health := a.metrics.Sample()
	_ = a.SendEvent(protocol.TypeNodeHeartbeat, protocol.NodeHeartbeatPayload{
		ActiveConns: totalConns,
		ActiveProxy: activeProxies,
		FrpsStatus:  frpsStatus,
		FrpsError:   frpsErr,
		Health:      health,
	})
	return deltas
}

func (a *Agent) replyRPC(reqID string, ok bool, errMsg string, data any) error {
	if reqID == "" {
		return nil
	}
	a.connMu.Lock()
	conn := a.conn
	a.connMu.Unlock()
	if conn == nil {
		return errors.New("master ws not connected")
	}
	var raw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		raw = b
	}
	env, err := protocol.NewEnvelope(protocol.TypeRPCReply, reqID, protocol.RPCReply{
		OK:    ok,
		Error: errMsg,
		Data:  raw,
	})
	if err != nil {
		return err
	}
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(env)
}

func (a *Agent) SendEvent(msgType string, payload any) error {
	a.connMu.Lock()
	conn := a.conn
	a.connMu.Unlock()
	if conn == nil {
		return errors.New("master ws not connected")
	}
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return err
	}
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(env)
}

func (a *Agent) CallRPC(msgType string, payload any, out any) error {
	a.connMu.Lock()
	conn := a.conn
	a.connMu.Unlock()
	if conn == nil {
		return errors.New("master ws not connected")
	}
	reqID := fmt.Sprintf("n%d", a.reqSeq.Add(1))
	ch := make(chan protocol.RPCReply, 1)

	a.rpcMu.Lock()
	a.pending[reqID] = ch
	a.rpcMu.Unlock()

	defer func() {
		a.rpcMu.Lock()
		delete(a.pending, reqID)
		a.rpcMu.Unlock()
	}()

	env, err := protocol.NewEnvelope(msgType, reqID, payload)
	if err != nil {
		return err
	}
	a.writeMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	writeErr := conn.WriteJSON(env)
	a.writeMu.Unlock()
	if writeErr != nil {
		return writeErr
	}

	select {
	case rep := <-ch:
		if !rep.OK {
			return errors.New(rep.Error)
		}
		if out != nil && len(rep.Data) > 0 {
			return json.Unmarshal(rep.Data, out)
		}
		return nil
	case <-time.After(10 * time.Second):
		return errors.New("master rpc timeout")
	}
}

func (a *Agent) deliverRPC(reqID string, rep protocol.RPCReply) {
	a.rpcMu.Lock()
	ch, ok := a.pending[reqID]
	a.rpcMu.Unlock()
	if ok {
		select {
		case ch <- rep:
		default:
		}
	}
}

func (a *Agent) failAllPending(reason string) {
	a.rpcMu.Lock()
	defer a.rpcMu.Unlock()
	for id, ch := range a.pending {
		select {
		case ch <- protocol.RPCReply{OK: false, Error: reason}:
		default:
		}
		delete(a.pending, id)
	}
}

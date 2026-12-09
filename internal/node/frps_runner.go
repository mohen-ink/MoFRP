package node

import (
	"context"
	"fmt"
	"log"
	"net"
	"sync"

	"github.com/fatedier/frp/pkg/config/types"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/metrics/mem"
	"github.com/fatedier/frp/server"

	"mofrp/pkg/protocol"
)

type trafficBaseline struct {
	lastIn  int64
	lastOut int64
}

// FrpsRunner manages the in-memory lifecycle of frp/server.Service, optional in-memory Auto-HTTPS proxy,
// and incremental metrics collection.
type FrpsRunner struct {
	bridge     *PluginBridge
	httpsProxy *HTTPSProxy

	mu               sync.Mutex
	configHash       string
	internalHTTPPort int
	svr              *server.Service
	cancel           context.CancelFunc
	baselines        map[string]trafficBaseline
	frpsStatus       string
	frpsError        string
}

func NewFrpsRunner(bridge *PluginBridge) *FrpsRunner {
	return &FrpsRunner{
		bridge:     bridge,
		httpsProxy: NewHTTPSProxy(),
		baselines:  make(map[string]trafficBaseline),
		frpsStatus: "stopped",
	}
}

func (r *FrpsRunner) HealthStatus() (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frpsStatus == "" {
		return "stopped", ""
	}
	return r.frpsStatus, r.frpsError
}

// ApplyConfig starts or smoothly reloads the in-memory frp/server when Master pushes a new config hash.
// If only the TLS certificate changes, the in-memory HTTPS proxy hot-swaps the certificate without restarting frps.
func (r *FrpsRunner) ApplyConfig(cfg protocol.NodeConfigPayload) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	wantAutoHTTPS := cfg.AutoHTTPS && cfg.VhostHTTPSPort > 0 && cfg.TLSCertPEM != "" && cfg.TLSKeyPEM != ""

	if r.svr != nil && r.configHash == cfg.ConfigHash {
		if wantAutoHTTPS {
			if err := r.httpsProxy.StartOrUpdate(fmt.Sprintf(":%d", cfg.VhostHTTPSPort), r.internalHTTPPort, cfg.TLSCertPEM, cfg.TLSKeyPEM, cfg.CertFingerprint); err != nil {
				log.Printf("[node] update Auto-HTTPS proxy failed: %v", err)
				r.frpsStatus = "error"
				r.frpsError = fmt.Sprintf("Auto-HTTPS 端口 %d 启动失败: %v", cfg.VhostHTTPSPort, err)
				return err
			}
		} else {
			r.httpsProxy.Close()
		}
		r.frpsStatus = "running"
		r.frpsError = ""
		return nil
	}

	fail := func(err error) error {
		r.frpsStatus = "error"
		r.frpsError = err.Error()
		r.configHash = ""
		return err
	}

	// Stop previous instance if reloading
	r.httpsProxy.Close()
	if r.svr != nil {
		log.Printf("[node] config hash changed (%s -> %s), reloading in-memory frp/server...", r.configHash, cfg.ConfigHash)
		if r.cancel != nil {
			r.cancel()
		}
		_ = r.svr.Close()
		r.svr = nil
	}

	allowPorts, err := types.NewPortsRangeSliceFromString(cfg.AllowPorts)
	if err != nil {
		return fail(fmt.Errorf("invalid allow_ports %q: %w", cfg.AllowPorts, err))
	}

	frpsHTTPPort := cfg.VhostHTTPPort
	frpsHTTPSPort := cfg.VhostHTTPSPort
	autoHTTPSPort := 0
	if wantAutoHTTPS {
		// Node's in-memory HTTPSProxy takes over VhostHTTPSPort and forwards decrypted HTTP to frps VhostHTTPPort.
		autoHTTPSPort = cfg.VhostHTTPSPort
		frpsHTTPSPort = 0
		if frpsHTTPPort == 0 {
			p, err := pickFreeLocalPort()
			if err != nil {
				return fail(fmt.Errorf("pick internal http port for auto-https: %w", err))
			}
			frpsHTTPPort = p
		}
	}

	// Pre-check all configured listening ports BEFORE calling frp/server.NewService so a conflict
	// (e.g. nginx occupying :80) never leaks an orphaned :7000 listener inside frps.
	if err := precheckBindPorts("0.0.0.0", cfg.BindPort, frpsHTTPPort, frpsHTTPSPort, autoHTTPSPort); err != nil {
		return fail(err)
	}

	detailedErr := true
	frpCfg := &v1.ServerConfig{
		BindAddr:               "0.0.0.0",
		BindPort:               cfg.BindPort,
		VhostHTTPPort:          frpsHTTPPort,
		VhostHTTPSPort:         frpsHTTPSPort,
		SubDomainHost:          cfg.SubDomainHost,
		AllowPorts:             allowPorts,
		DetailedErrorsToClient: &detailedErr,
		Auth: v1.AuthServerConfig{
			Method: v1.AuthMethodToken,
			Token:  cfg.SharedToken,
		},
		HTTPPlugins: []v1.HTTPPluginOptions{
			{
				Name: "mofrp-zero-trust",
				Addr: r.bridge.Addr(),
				Path: r.bridge.Path(),
				Ops:  []string{"Login", "NewProxy", "CloseProxy", "Ping", "NewWorkConn"},
			},
		},
	}
	if err := frpCfg.Complete(); err != nil {
		return fail(fmt.Errorf("complete frps config: %w", err))
	}

	svr, err := server.NewService(frpCfg)
	if err != nil {
		return fail(fmt.Errorf("create frp server service: %w", err))
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.svr = svr
	r.cancel = cancel
	r.configHash = cfg.ConfigHash
	r.internalHTTPPort = frpsHTTPPort

	go func() {
		log.Printf("[node] in-memory frp/server started (bind=:%d, http=:%d, https=:%d, auto_https=%v, sub=%s, ports=%s)",
			cfg.BindPort, frpsHTTPPort, cfg.VhostHTTPSPort, wantAutoHTTPS, cfg.SubDomainHost, cfg.AllowPorts)
		svr.Run(ctx)
		log.Printf("[node] in-memory frp/server exited")
	}()

	if wantAutoHTTPS {
		if err := r.httpsProxy.StartOrUpdate(fmt.Sprintf(":%d", cfg.VhostHTTPSPort), frpsHTTPPort, cfg.TLSCertPEM, cfg.TLSKeyPEM, cfg.CertFingerprint); err != nil {
			log.Printf("[node] start Auto-HTTPS proxy failed: %v", err)
			return fail(fmt.Errorf("Auto-HTTPS 端口 %d 启动失败: %w", cfg.VhostHTTPSPort, err))
		}
	}
	r.frpsStatus = "running"
	r.frpsError = ""
	return nil
}

func precheckBindPorts(bindAddr string, ports ...int) error {
	seen := make(map[int]bool, len(ports))
	opened := make([]net.Listener, 0, len(ports))
	defer func() {
		for _, ln := range opened {
			_ = ln.Close()
		}
	}()
	for _, p := range ports {
		if p <= 0 || seen[p] {
			continue
		}
		seen[p] = true
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", bindAddr, p))
		if err != nil {
			return fmt.Errorf("端口 %d 已被占用或无法监听: %w", p, err)
		}
		opened = append(opened, ln)
	}
	return nil
}

func pickFreeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// CollectTrafficDeltas reads frp's in-memory StatsCollector and computes incremental bytes since last call.
func (r *FrpsRunner) CollectTrafficDeltas() ([]protocol.ProxyTrafficDelta, int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.svr == nil || mem.StatsCollector == nil {
		return nil, 0, 0
	}

	proxyTypes := []string{"tcp", "udp", "http", "https"}
	var deltas []protocol.ProxyTrafficDelta
	totalConns := 0
	activeProxies := 0

	for _, pt := range proxyTypes {
		proxies := mem.StatsCollector.GetProxiesByType(pt)
		for _, p := range proxies {
			if p == nil || p.Name == "" {
				continue
			}
			activeProxies++
			totalConns += int(p.CurConns)

			prev := r.baselines[p.Name]
			deltaIn := p.TodayTrafficIn - prev.lastIn
			deltaOut := p.TodayTrafficOut - prev.lastOut
			// Handle daily counter reset or proxy restart
			if deltaIn < 0 {
				deltaIn = p.TodayTrafficIn
			}
			if deltaOut < 0 {
				deltaOut = p.TodayTrafficOut
			}
			r.baselines[p.Name] = trafficBaseline{
				lastIn:  p.TodayTrafficIn,
				lastOut: p.TodayTrafficOut,
			}

			deltas = append(deltas, protocol.ProxyTrafficDelta{
				ProxyName: p.Name,
				BytesIn:   deltaIn,
				BytesOut:  deltaOut,
				CurConns:  p.CurConns,
			})
		}
	}
	return deltas, totalConns, activeProxies
}

func (r *FrpsRunner) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.httpsProxy.Close()
	if r.cancel != nil {
		r.cancel()
	}
	if r.svr != nil {
		_ = r.svr.Close()
		r.svr = nil
	}
	r.frpsStatus = "stopped"
	r.frpsError = ""
}

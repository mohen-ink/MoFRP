package node

import (
	"context"
	"fmt"
	"log"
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

// FrpsRunner manages the in-memory lifecycle of frp/server.Service and incremental metrics collection.
type FrpsRunner struct {
	bridge *PluginBridge

	mu         sync.Mutex
	configHash string
	svr        *server.Service
	cancel     context.CancelFunc
	baselines  map[string]trafficBaseline
}

func NewFrpsRunner(bridge *PluginBridge) *FrpsRunner {
	return &FrpsRunner{
		bridge:    bridge,
		baselines: make(map[string]trafficBaseline),
	}
}

// ApplyConfig starts or smoothly reloads the in-memory frp/server when Master pushes a new config hash.
func (r *FrpsRunner) ApplyConfig(cfg protocol.NodeConfigPayload) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.svr != nil && r.configHash == cfg.ConfigHash {
		return nil
	}

	// Stop previous instance if reloading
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
		return fmt.Errorf("invalid allow_ports %q: %w", cfg.AllowPorts, err)
	}

	detailedErr := true
	frpCfg := &v1.ServerConfig{
		BindAddr:               "0.0.0.0",
		BindPort:               cfg.BindPort,
		VhostHTTPPort:          cfg.VhostHTTPPort,
		VhostHTTPSPort:         cfg.VhostHTTPSPort,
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
		return fmt.Errorf("complete frps config: %w", err)
	}

	svr, err := server.NewService(frpCfg)
	if err != nil {
		return fmt.Errorf("create frp server service: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.svr = svr
	r.cancel = cancel
	r.configHash = cfg.ConfigHash

	go func() {
		log.Printf("[node] in-memory frp/server started (bind=:%d, http=:%d, https=:%d, sub=%s, ports=%s)",
			cfg.BindPort, cfg.VhostHTTPPort, cfg.VhostHTTPSPort, cfg.SubDomainHost, cfg.AllowPorts)
		svr.Run(ctx)
		log.Printf("[node] in-memory frp/server exited")
	}()
	return nil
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
	if r.cancel != nil {
		r.cancel()
	}
	if r.svr != nil {
		_ = r.svr.Close()
		r.svr = nil
	}
}

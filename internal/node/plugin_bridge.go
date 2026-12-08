package node

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"mofrp/pkg/crypto"
	"mofrp/pkg/protocol"
)

type pluginRequest struct {
	Version string          `json:"version"`
	Op      string          `json:"op"`
	Content json.RawMessage `json:"content"`
}

type pluginResponse struct {
	Reject       bool   `json:"reject"`
	RejectReason string `json:"reject_reason,omitempty"`
	Unchange     bool   `json:"unchange"`
	Content      any    `json:"content,omitempty"`
}

type keepAliveCacheEntry struct {
	allowed bool
	reason  string
	exp     time.Time
}

// PluginBridge runs a loopback-only HTTP server inside mofrp-node that bridges
// frp/server's HTTP plugin hooks to Master over the Node WebSocket RPC channel.
type PluginBridge struct {
	agent    *Agent
	listener net.Listener
	server   *http.Server
	path     string

	mu            sync.RWMutex
	kickedClients map[string]time.Time // userKey or runID -> expiry
	kickedProxies map[string]time.Time // full proxyName -> expiry
	keepAlive     map[string]keepAliveCacheEntry
}

func NewPluginBridge(agent *Agent) (*PluginBridge, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen loopback plugin bridge: %w", err)
	}
	secretPath, err := crypto.RandomHex(16)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	b := &PluginBridge{
		agent:         agent,
		listener:      ln,
		path:          "/plugin/" + secretPath,
		kickedClients: make(map[string]time.Time),
		kickedProxies: make(map[string]time.Time),
		keepAlive:     make(map[string]keepAliveCacheEntry),
	}
	mux := http.NewServeMux()
	mux.HandleFunc(b.path, b.handlePlugin)
	b.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := b.server.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[node] plugin bridge error: %v", err)
		}
	}()
	return b, nil
}

func (b *PluginBridge) Addr() string {
	return b.listener.Addr().String()
}

func (b *PluginBridge) Path() string {
	return b.path
}

func (b *PluginBridge) Close(ctx context.Context) error {
	return b.server.Shutdown(ctx)
}

// MarkClientKicked immediately blocks Ping / NewWorkConn / NewProxy for a kicked client/runID.
func (b *PluginBridge) MarkClientKicked(userKey, runID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	exp := time.Now().Add(5 * time.Minute)
	if userKey != "" {
		b.kickedClients[userKey] = exp
	}
	if runID != "" {
		b.kickedClients["run:"+runID] = exp
	}
	// Clear cached keep-alive entries for this user
	for k := range b.keepAlive {
		delete(b.keepAlive, k)
	}
}

// ClearClientKick allows a client to re-login after a fresh legitimate Login handshake.
func (b *PluginBridge) ClearClientKick(userKey, runID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.kickedClients, userKey)
	if runID != "" {
		delete(b.kickedClients, "run:"+runID)
	}
}

func (b *PluginBridge) MarkProxyKicked(proxyName string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.kickedProxies[proxyName] = time.Now().Add(2 * time.Minute)
}

func (b *PluginBridge) isClientKicked(userKey, runID string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	now := time.Now()
	if exp, ok := b.kickedClients[userKey]; ok && now.Before(exp) {
		return true
	}
	if runID != "" {
		if exp, ok := b.kickedClients["run:"+runID]; ok && now.Before(exp) {
			return true
		}
	}
	return false
}

func (b *PluginBridge) handlePlugin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req pluginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writePluginResp(w, pluginResponse{Reject: true, RejectReason: "invalid plugin request"})
		return
	}

	switch req.Op {
	case "Login":
		writePluginResp(w, b.onLogin(req.Content))
	case "NewProxy":
		writePluginResp(w, b.onNewProxy(req.Content))
	case "CloseProxy":
		b.onCloseProxy(req.Content)
		writePluginResp(w, pluginResponse{Reject: false, Unchange: true})
	case "Ping":
		writePluginResp(w, b.onKeepAlive(protocol.TypeAuthPing, req.Content))
	case "NewWorkConn":
		writePluginResp(w, b.onKeepAlive(protocol.TypeAuthNewWorkConn, req.Content))
	default:
		writePluginResp(w, pluginResponse{Reject: false, Unchange: true})
	}
}

func (b *PluginBridge) onLogin(raw json.RawMessage) pluginResponse {
	var body struct {
		Version string            `json:"version"`
		User    string            `json:"user"`
		RunID   string            `json:"run_id"`
		Metas   map[string]string `json:"metas"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return pluginResponse{Reject: true, RejectReason: "malformed login payload"}
	}

	var resp protocol.AuthLoginResp
	err := b.agent.CallRPC(protocol.TypeAuthLogin, protocol.AuthLoginReq{
		NodeID:    b.agent.NodeID,
		User:      body.User,
		RunID:     body.RunID,
		Metas:     body.Metas,
		ClientVer: body.Version,
	}, &resp)
	if err != nil {
		return pluginResponse{Reject: true, RejectReason: "master auth unavailable: " + err.Error()}
	}
	if !resp.Allowed {
		return pluginResponse{Reject: true, RejectReason: resp.Reject}
	}
	b.ClearClientKick(body.User, body.RunID)
	return pluginResponse{Reject: false, Unchange: true}
}

func (b *PluginBridge) onNewProxy(raw json.RawMessage) pluginResponse {
	var body struct {
		User struct {
			User  string            `json:"user"`
			Metas map[string]string `json:"metas"`
			RunID string            `json:"run_id"`
		} `json:"user"`
		ProxyName     string            `json:"proxy_name"`
		ProxyType     string            `json:"proxy_type"`
		RemotePort    int               `json:"remote_port"`
		SubDomain     string            `json:"subdomain"`
		CustomDomains []string          `json:"custom_domains"`
		Metas         map[string]string `json:"metas"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return pluginResponse{Reject: true, RejectReason: "malformed new_proxy payload"}
	}

	var resp protocol.AuthNewProxyResp
	err := b.agent.CallRPC(protocol.TypeAuthNewProxy, protocol.AuthNewProxyReq{
		NodeID:        b.agent.NodeID,
		User:          body.User.User,
		RunID:         body.User.RunID,
		ProxyName:     body.ProxyName,
		ProxyType:     body.ProxyType,
		RemotePort:    body.RemotePort,
		SubDomain:     body.SubDomain,
		CustomDomains: body.CustomDomains,
		Metas:         body.Metas,
	}, &resp)
	if err != nil {
		return pluginResponse{Reject: true, RejectReason: "master auth unavailable: " + err.Error()}
	}
	if !resp.Allowed {
		return pluginResponse{Reject: true, RejectReason: resp.Reject}
	}

	// Enforce server-side bandwidth limit by rewriting NewProxyContent if configured
	if resp.BandwidthLimit != "" {
		var contentMap map[string]any
		if err := json.Unmarshal(raw, &contentMap); err == nil {
			contentMap["bandwidth_limit"] = resp.BandwidthLimit
			contentMap["bandwidth_limit_mode"] = "server"
			return pluginResponse{
				Reject:   false,
				Unchange: false,
				Content:  contentMap,
			}
		}
	}

	return pluginResponse{Reject: false, Unchange: true}
}

func (b *PluginBridge) onKeepAlive(msgType string, raw json.RawMessage) pluginResponse {
	var body struct {
		User struct {
			User  string `json:"user"`
			RunID string `json:"run_id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return pluginResponse{Reject: true, RejectReason: "malformed keepalive payload"}
	}
	userKey := body.User.User
	runID := body.User.RunID

	if b.isClientKicked(userKey, runID) {
		return pluginResponse{Reject: true, RejectReason: "client kicked by server"}
	}

	cacheKey := userKey + "|" + runID
	b.mu.RLock()
	entry, ok := b.keepAlive[cacheKey]
	b.mu.RUnlock()
	if ok && time.Now().Before(entry.exp) {
		if !entry.allowed {
			return pluginResponse{Reject: true, RejectReason: entry.reason}
		}
		return pluginResponse{Reject: false, Unchange: true}
	}

	var resp protocol.AuthPingResp
	err := b.agent.CallRPC(msgType, protocol.AuthPingReq{
		NodeID: b.agent.NodeID,
		User:   userKey,
		RunID:  runID,
	}, &resp)
	if err != nil {
		// Fail-open briefly during transient master restart (master 60s grace handles prolonged disconnect)
		return pluginResponse{Reject: false, Unchange: true}
	}

	b.mu.Lock()
	b.keepAlive[cacheKey] = keepAliveCacheEntry{
		allowed: resp.Allowed,
		reason:  resp.Reject,
		exp:     time.Now().Add(5 * time.Second),
	}
	b.mu.Unlock()

	if !resp.Allowed {
		b.MarkClientKicked(userKey, runID)
		return pluginResponse{Reject: true, RejectReason: resp.Reject}
	}
	return pluginResponse{Reject: false, Unchange: true}
}

func (b *PluginBridge) onCloseProxy(raw json.RawMessage) {
	var body struct {
		User struct {
			RunID string `json:"run_id"`
		} `json:"user"`
		ProxyName string `json:"proxy_name"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return
	}
	_ = b.agent.SendEvent(protocol.TypeEventCloseProxy, protocol.EventCloseProxyPayload{
		NodeID:    b.agent.NodeID,
		ProxyName: body.ProxyName,
		RunID:     body.User.RunID,
	})
}

func writePluginResp(w http.ResponseWriter, resp pluginResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

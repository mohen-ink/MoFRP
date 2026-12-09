package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"mofrp/pkg/protocol"
)

type EngineState struct {
	Version   string                         `json:"version"`
	LoggedIn  bool                           `json:"logged_in"`
	Connected bool                           `json:"connected"`
	Paused    bool                           `json:"paused"`
	LastError string                         `json:"last_error,omitempty"`
	Session   *Session                       `json:"session,omitempty"`
	Tunnels   []protocol.TunnelSpec          `json:"tunnels"`
	Statuses  []protocol.TunnelRuntimeStatus `json:"statuses"`
	Update    UpdateProgress                 `json:"update"`
}

// Engine manages the persistent Master WS control channel, heartbeat interlock,
// and coordinates TunnelPool in memory.
type Engine struct {
	SessionPath string
	Logs        *LogBuffer
	Pool        *TunnelPool

	mu        sync.RWMutex
	session   *Session
	connected bool
	lastErr   string
	cancelRun context.CancelFunc

	connMu  sync.Mutex
	conn    *websocket.Conn
	writeMu sync.Mutex

	rpcMu   sync.Mutex
	pending map[string]chan protocol.RPCReply
	reqSeq  atomic.Uint64

	statusSubsMu sync.Mutex
	statusSubs   map[chan EngineState]struct{}

	updateMu   sync.Mutex
	updateProg UpdateProgress
}

func NewEngine(sessionPath string) *Engine {
	if sessionPath == "" {
		sessionPath = DefaultSessionPath()
	}
	logs := NewLogBuffer(400)
	e := &Engine{
		SessionPath: sessionPath,
		Logs:        logs,
		pending:     make(map[string]chan protocol.RPCReply),
		statusSubs:  make(map[chan EngineState]struct{}),
		updateProg:  UpdateProgress{Stage: "idle"},
	}
	e.Pool = NewTunnelPool(e.requestConnectToken, logs)
	if s, err := LoadSession(sessionPath); err == nil {
		e.session = s
	}
	return e
}

func (e *Engine) HasSession() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.session != nil
}

func (e *Engine) Start() {
	e.mu.Lock()
	if e.session == nil {
		e.mu.Unlock()
		return
	}
	if e.cancelRun != nil {
		e.cancelRun()
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancelRun = cancel
	e.mu.Unlock()

	go e.runLoop(ctx)
}

func (e *Engine) Stop() {
	e.mu.Lock()
	if e.cancelRun != nil {
		e.cancelRun()
		e.cancelRun = nil
	}
	e.connected = false
	e.mu.Unlock()

	e.connMu.Lock()
	if e.conn != nil {
		_ = e.conn.Close()
		e.conn = nil
	}
	e.connMu.Unlock()

	e.Pool.StopAll()
	e.notifyState()
}

func (e *Engine) Login(masterURL, username, password, deviceName string, existingClientID uint) (*Session, error) {
	var prevUID string
	e.mu.RLock()
	if e.session != nil {
		prevUID = e.session.DeviceUID
	}
	e.mu.RUnlock()
	uid := LoadOrCreateDeviceUID(e.SessionPath, prevUID)

	s, err := LoginWithPassword(masterURL, username, password, deviceName, uid, existingClientID)
	if err != nil {
		return nil, err
	}
	return e.activateSession(s)
}

func (e *Engine) LoginWithCode(code, deviceName string, existingClientID uint) (*Session, error) {
	var prevUID string
	e.mu.RLock()
	if e.session != nil {
		prevUID = e.session.DeviceUID
	}
	e.mu.RUnlock()
	uid := LoadOrCreateDeviceUID(e.SessionPath, prevUID)

	s, err := LoginWithLaunchCode(code, deviceName, uid, existingClientID)
	if err != nil {
		return nil, err
	}
	return e.activateSession(s)
}

func (e *Engine) activateSession(s *Session) (*Session, error) {
	if err := SaveSession(e.SessionPath, s); err != nil {
		return nil, fmt.Errorf("save session: %w", err)
	}

	e.Stop()
	e.mu.Lock()
	e.session = s
	e.lastErr = ""
	e.mu.Unlock()

	e.Logs.Append("info", "Logged in as %s (device #%d %q)", s.Username, s.ClientID, s.DeviceName)
	e.Start()
	e.notifyState()
	return s, nil
}

func (e *Engine) Logout() error {
	e.Stop()
	e.mu.Lock()
	e.session = nil
	e.lastErr = ""
	e.mu.Unlock()
	_ = ClearSession(e.SessionPath)
	e.Logs.Append("info", "Logged out and cleared local device session")
	e.notifyState()
	return nil
}

func (e *Engine) SetPaused(paused bool) {
	e.Pool.SetPaused(paused)
	e.notifyState()
}

func (e *Engine) State() EngineState {
	e.mu.RLock()
	var sessCopy *Session
	if e.session != nil {
		cp := *e.session
		// Redact device_session_token from generic status views; JWT is still needed by Tauri UI to call Master REST API
		cp.DeviceSessionToken = ""
		sessCopy = &cp
	}
	e.updateMu.Lock()
	upd := e.updateProg
	e.updateMu.Unlock()

	st := EngineState{
		Version:   ClientVersion,
		LoggedIn:  e.session != nil,
		Connected: e.connected,
		Paused:    e.Pool.IsPaused(),
		LastError: e.lastErr,
		Session:   sessCopy,
		Tunnels:   e.Pool.SnapshotTunnels(),
		Statuses:  e.Pool.SnapshotStatuses(),
		Update:    upd,
	}
	e.mu.RUnlock()
	return st
}

func (e *Engine) GetUpdateConfig() UpdateConfig {
	return LoadUpdateConfig(e.SessionPath)
}

func (e *Engine) SaveUpdateConfig(cfg UpdateConfig) (UpdateConfig, error) {
	return SaveUpdateConfig(e.SessionPath, cfg)
}

func (e *Engine) CheckUpdate(ctx context.Context, opts UpdateOptions) (*UpdateCheckResult, error) {
	if strings.TrimSpace(opts.Mode) == "" {
		opts.Mode = "desktop"
	}
	return CheckGitHubUpdate(ctx, e.SessionPath, opts)
}

// StartDesktopUpdate downloads and verifies the desktop installer (or platform binary) from GitHub Releases asynchronously.
func (e *Engine) StartDesktopUpdate(opts UpdateOptions) error {
	if strings.TrimSpace(opts.Mode) == "" {
		opts.Mode = "desktop"
	}
	cfg := mergeUpdateConfig(LoadUpdateConfig(e.SessionPath), opts)
	if _, err := ValidateUpdateProxyURL(cfg.ProxyURL); err != nil {
		return err
	}

	e.updateMu.Lock()
	if e.updateProg.Active {
		e.updateMu.Unlock()
		return errors.New("已有更新任务正在进行中")
	}
	e.updateProg = UpdateProgress{
		Active:  true,
		Stage:   "checking",
		Version: strings.TrimSpace(opts.Tag),
		Message: "正在准备下载更新...",
	}
	e.updateMu.Unlock()
	e.notifyState()

	go func() {
		stageDir := filepath.Join(os.TempDir(), "mofrp-update")
		e.Logs.Append("info", "Starting client update from GitHub (repo=%s mirror=%v)", cfg.GitHubRepo, cfg.UseGitHubMirror)
		res, err := DownloadVerifiedClientAsset(context.Background(), e.SessionPath, opts, stageDir, func(p UpdateProgress) {
			e.updateMu.Lock()
			e.updateProg = p
			e.updateMu.Unlock()
			e.notifyState()
		})
		if err != nil {
			e.Logs.Append("error", "Client update failed: %v", err)
			e.updateMu.Lock()
			e.updateProg = UpdateProgress{
				Active:  false,
				Stage:   "error",
				Version: strings.TrimSpace(opts.Tag),
				Message: "更新失败",
				Error:   err.Error(),
			}
			e.updateMu.Unlock()
			e.notifyState()
			return
		}
		e.Logs.Append("info", "Client update %s verified ready: %s", res.Version, res.InstallerPath)
	}()
	return nil
}

func (e *Engine) SubscribeState() chan EngineState {
	ch := make(chan EngineState, 16)
	e.statusSubsMu.Lock()
	e.statusSubs[ch] = struct{}{}
	e.statusSubsMu.Unlock()
	return ch
}

func (e *Engine) UnsubscribeState(ch chan EngineState) {
	e.statusSubsMu.Lock()
	delete(e.statusSubs, ch)
	e.statusSubsMu.Unlock()
	close(ch)
}

func (e *Engine) notifyState() {
	st := e.State()
	e.statusSubsMu.Lock()
	subs := make([]chan EngineState, 0, len(e.statusSubs))
	for ch := range e.statusSubs {
		subs = append(subs, ch)
	}
	e.statusSubsMu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- st:
		default:
		}
	}
}

func (e *Engine) runLoop(ctx context.Context) {
	// Heartbeat & status reporter loop
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		statusTicker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		defer statusTicker.Stop()
		lastStatus := make(map[uint]string)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = e.sendEvent(protocol.TypeClientHeartbeat, map[string]any{"ts": time.Now().Unix()})
			case <-statusTicker.C:
				statuses := e.Pool.SnapshotStatuses()
				for _, st := range statuses {
					sig := st.Status + "|" + st.Error
					if prev, ok := lastStatus[st.TunnelID]; !ok || prev != sig {
						lastStatus[st.TunnelID] = sig
						switch st.Status {
						case "running":
							e.Logs.Append("info", "Tunnel %s is running", st.ProxyName)
						case "error":
							e.Logs.Append("error", "Tunnel %s error: %s", st.ProxyName, st.Error)
						}
					}
				}
				if len(statuses) > 0 {
					_ = e.sendEvent(protocol.TypeTunnelStatusReport, protocol.TunnelStatusReportPayload{
						Statuses: statuses,
					})
				}
				e.notifyState()
			}
		}
	}()

	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		revoked, err := e.connectOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if revoked {
			e.Logs.Append("error", "Device session was revoked by Master; stopping client")
			_ = e.Logout()
			return
		}

		e.mu.Lock()
		e.connected = false
		if err != nil {
			e.lastErr = err.Error()
		}
		e.mu.Unlock()
		e.notifyState()

		e.Logs.Append("warn", "Control channel disconnected: %v (reconnecting in %s)", err, backoff)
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

func (e *Engine) connectOnce(ctx context.Context) (bool, error) {
	e.mu.RLock()
	sess := e.session
	e.mu.RUnlock()
	if sess == nil {
		return false, errors.New("not logged in")
	}

	wsURL, err := buildClientWSURL(sess.MasterURL, sess.DeviceSessionToken)
	if err != nil {
		return false, err
	}

	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		if resp != nil && resp.StatusCode == 401 {
			return true, errors.New("session rejected (HTTP 401)")
		}
		return false, err
	}

	e.connMu.Lock()
	e.conn = conn
	e.connMu.Unlock()

	e.mu.Lock()
	e.connected = true
	e.lastErr = ""
	e.mu.Unlock()
	e.notifyState()

	defer func() {
		e.connMu.Lock()
		if e.conn == conn {
			e.conn = nil
		}
		e.connMu.Unlock()
		_ = conn.Close()
		e.failAllPending("control channel closed")
	}()

	e.Logs.Append("info", "Connected control channel to %s (device #%d)", sess.MasterURL, sess.ClientID)
	_ = e.sendEvent(protocol.TypeClientHello, protocol.ClientHelloPayload{
		ClientID:        sess.ClientID,
		Version:         ClientVersion,
		OSArch:          runtime.GOOS + "/" + runtime.GOARCH,
		ProtocolVersion: protocol.ProtocolVersion,
	})

	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		default:
		}
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return false, err
		}
		switch env.Type {
		case protocol.TypeRPCReply:
			var rep protocol.RPCReply
			if json.Unmarshal(env.Payload, &rep) == nil {
				e.deliverRPC(env.ReqID, rep)
			}
		case protocol.TypeSyncTunnels:
			var p protocol.SyncTunnelsPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				e.Logs.Append("info", "Received tunnel sync rev#%d (%d tunnel(s))", p.Revision, len(p.Tunnels))
				e.Pool.ApplyTunnels(p.Tunnels)
				e.notifyState()
			}
		case protocol.TypeForceDisconnect:
			var p protocol.ForceDisconnectPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				e.Logs.Append("warn", "Master requested disconnect: %s", p.Reason)
				e.Pool.StopAll()
				if p.Revoked {
					return true, errors.New(p.Reason)
				}
				return false, errors.New(p.Reason)
			}
		}
	}
}

func (e *Engine) requestConnectToken(nodeID uint) (*protocol.ReqConnectTokenResp, error) {
	var resp protocol.ReqConnectTokenResp
	if err := e.callRPC(protocol.TypeReqConnectToken, protocol.ReqConnectTokenReq{NodeID: nodeID}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (e *Engine) sendEvent(msgType string, payload any) error {
	e.connMu.Lock()
	conn := e.conn
	e.connMu.Unlock()
	if conn == nil {
		return errors.New("control ws offline")
	}
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return err
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(env)
}

func (e *Engine) callRPC(msgType string, payload any, out any) error {
	e.connMu.Lock()
	conn := e.conn
	e.connMu.Unlock()
	if conn == nil {
		return errors.New("control ws offline")
	}
	reqID := fmt.Sprintf("c%d", e.reqSeq.Add(1))
	ch := make(chan protocol.RPCReply, 1)

	e.rpcMu.Lock()
	e.pending[reqID] = ch
	e.rpcMu.Unlock()
	defer func() {
		e.rpcMu.Lock()
		delete(e.pending, reqID)
		e.rpcMu.Unlock()
	}()

	env, err := protocol.NewEnvelope(msgType, reqID, payload)
	if err != nil {
		return err
	}
	e.writeMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	writeErr := conn.WriteJSON(env)
	e.writeMu.Unlock()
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
		return errors.New("rpc timeout")
	}
}

func (e *Engine) deliverRPC(reqID string, rep protocol.RPCReply) {
	e.rpcMu.Lock()
	ch, ok := e.pending[reqID]
	e.rpcMu.Unlock()
	if ok {
		select {
		case ch <- rep:
		default:
		}
	}
}

func (e *Engine) failAllPending(reason string) {
	e.rpcMu.Lock()
	defer e.rpcMu.Unlock()
	for id, ch := range e.pending {
		select {
		case ch <- protocol.RPCReply{OK: false, Error: reason}:
		default:
		}
		delete(e.pending, id)
	}
}

func buildClientWSURL(masterURL, token string) (string, error) {
	raw := strings.TrimRight(masterURL, "/")
	switch {
	case strings.HasPrefix(raw, "https://"):
		raw = "wss://" + strings.TrimPrefix(raw, "https://")
	case strings.HasPrefix(raw, "http://"):
		raw = "ws://" + strings.TrimPrefix(raw, "http://")
	case !strings.HasPrefix(raw, "ws://") && !strings.HasPrefix(raw, "wss://"):
		raw = "ws://" + raw
	}
	u, err := url.Parse(raw + "/ws/client")
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

package client

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var ipcUpgrader = websocket.Upgrader{
	ReadBufferSize:  2048,
	WriteBufferSize: 2048,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// IPCServer exposes an authenticated loopback HTTP/WS interface exclusively for the Tauri v2 host.
type IPCServer struct {
	engine *Engine
	secret string
	ln     net.Listener
	srv    *http.Server
}

func StartIPCServer(engine *Engine, port int, secret string) (*IPCServer, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &IPCServer{
		engine: engine,
		secret: secret,
		ln:     ln,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ipc/status", s.auth(s.handleStatus))
	mux.HandleFunc("/ipc/login", s.auth(s.handleLogin))
	mux.HandleFunc("/ipc/logout", s.auth(s.handleLogout))
	mux.HandleFunc("/ipc/pause", s.auth(s.handlePause))
	mux.HandleFunc("/ipc/resume", s.auth(s.handleResume))
	mux.HandleFunc("/ipc/reconnect", s.auth(s.handleReconnect))
	mux.HandleFunc("/ipc/refresh-token", s.auth(s.handleRefreshToken))
	mux.HandleFunc("/ipc/logs", s.auth(s.handleLogs))
	mux.HandleFunc("/ipc/update/config", s.auth(s.handleUpdateConfig))
	mux.HandleFunc("/ipc/update/check", s.auth(s.handleUpdateCheck))
	mux.HandleFunc("/ipc/update/apply", s.auth(s.handleUpdateApply))
	mux.HandleFunc("/ipc/ws", s.auth(s.handleWS))

	s.srv = &http.Server{
		Handler:           s.cors(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.srv.Serve(ln)
	}()
	return s, nil
}

func (s *IPCServer) Addr() string {
	return s.ln.Addr().String()
}

func (s *IPCServer) Shutdown(ctx context.Context) error {
	return s.srv.Shutdown(ctx)
}

func (s *IPCServer) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-MoFRP-IPC-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *IPCServer) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-MoFRP-IPC-Token")
		if tok == "" {
			tok = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.secret)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized ipc request"})
			return
		}
		next(w, r)
	}
}

func (s *IPCServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		LaunchCode       string `json:"launch_code"`
		MasterURL        string `json:"master_url"`
		Username         string `json:"username"`
		Password         string `json:"password"`
		DeviceName       string `json:"device_name"`
		ExistingClientID uint   `json:"existing_client_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	var err error
	if strings.TrimSpace(body.LaunchCode) != "" {
		_, err = s.engine.LoginWithCode(body.LaunchCode, body.DeviceName, body.ExistingClientID)
	} else {
		_, err = s.engine.Login(body.MasterURL, body.Username, body.Password, body.DeviceName, body.ExistingClientID)
	}
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	_ = s.engine.Logout()
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handlePause(w http.ResponseWriter, r *http.Request) {
	s.engine.SetPaused(true)
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleResume(w http.ResponseWriter, r *http.Request) {
	s.engine.SetPaused(false)
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleReconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if err := s.engine.Reconnect(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleRefreshToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if _, err := s.engine.RefreshJWT(); err != nil {
		switch {
		case errors.Is(err, ErrRefreshUnsupported):
			writeJSON(w, http.StatusNotImplemented, map[string]string{"error": err.Error(), "code": "unsupported"})
		case errors.Is(err, ErrSessionRevoked):
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error(), "code": "revoked"})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		}
		return
	}
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.engine.Logs.Snapshot()})
}

func (s *IPCServer) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.engine.GetUpdateConfig())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var cfg UpdateConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	saved, err := s.engine.SaveUpdateConfig(cfg)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *IPCServer) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var opts UpdateOptions
	if r.Method == http.MethodPost && r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&opts)
	}
	if strings.TrimSpace(opts.Mode) == "" {
		opts.Mode = "desktop"
	}
	res, err := s.engine.CheckUpdate(r.Context(), opts)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *IPCServer) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var opts UpdateOptions
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&opts)
	}
	if strings.TrimSpace(opts.Mode) == "" {
		opts.Mode = "desktop"
	}
	if err := s.engine.StartDesktopUpdate(opts); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.engine.State())
}

func (s *IPCServer) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := ipcUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	stateCh := s.engine.SubscribeState()
	defer s.engine.UnsubscribeState(stateCh)
	logCh := s.engine.Logs.Subscribe()
	defer s.engine.Logs.Unsubscribe(logCh)

	// Send initial snapshot
	_ = conn.WriteJSON(map[string]any{"type": "state", "data": s.engine.State()})
	_ = conn.WriteJSON(map[string]any{"type": "logs_init", "data": s.engine.Logs.Snapshot()})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case st := <-stateCh:
			if err := conn.WriteJSON(map[string]any{"type": "state", "data": st}); err != nil {
				return
			}
		case entry := <-logCh:
			if err := conn.WriteJSON(map[string]any{"type": "log", "data": entry}); err != nil {
				return
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

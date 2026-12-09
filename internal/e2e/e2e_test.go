package e2e

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mofrp/internal/client"
	"mofrp/internal/master/api"
	"mofrp/internal/master/hub"
	"mofrp/internal/master/service"
	"mofrp/internal/master/store"
	"mofrp/internal/node"
)

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pickFreePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestEndToEndMasterNodeClient(t *testing.T) {
	// 1. Start Master server with SQLite in-memory and short 2s grace period for fast verification
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, _, err := st.EnsureAdmin("admin", "admin12345"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}
	var admin store.User
	st.DB.Where("username = ?", "admin").First(&admin)

	h := hub.NewHub("e2e-token-secret", 2*time.Second)
	svc := service.NewMasterService(st, h, "e2e-jwt-secret")
	srv := api.NewServer(svc, true)
	masterHTTP := httptest.NewServer(srv.Engine())
	defer masterHTTP.Close()
	defer h.Shutdown(context.Background())

	// 2. Create Node on Master with free local ports
	bindPort := pickFreePort(t)
	vhostHTTPPort := pickFreePort(t)
	remotePort := pickFreePort(t)
	allowRange := fmt.Sprintf("%d-%d", remotePort, remotePort+5)

	nd, nodeSecret, err := svc.CreateNode(admin.ID, admin.Username, service.NodeInput{
		Name:           "local-e2e",
		Host:           "127.0.0.1",
		BindPort:       bindPort,
		VhostHTTPPort:  vhostHTTPPort,
		VhostHTTPSPort: 0,
		SubDomainHost:  "localtest.me",
		AllowPorts:     allowRange,
		AllowProtocols: "tcp,udp,http,https",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// 3. Start mofrp-node (in-memory frp/server v0.72.0)
	nodeAgent, err := node.NewAgent(masterHTTP.URL, nd.ID, nodeSecret)
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	nodeCtx, nodeCancel := context.WithCancel(context.Background())
	defer nodeCancel()
	go func() {
		_ = nodeAgent.Run(nodeCtx)
	}()

	// Wait for node online & frps listening
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if h.IsNodeOnline(nd.ID) {
			if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", bindPort), 200*time.Millisecond); err == nil {
				_ = c.Close()
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !h.IsNodeOnline(nd.ID) {
		t.Fatal("node failed to come online")
	}

	// Verify node immediately reported frps_status=running and host cpu_cores, and Master->Node log RPC works
	var storedNode store.Node
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st.DB.First(&storedNode, nd.ID)
		if storedNode.FrpsStatus == "running" && storedNode.CPUCores > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if storedNode.FrpsStatus != "running" || storedNode.CPUCores <= 0 {
		t.Fatalf("expected node frps_status=running & cpu_cores>0, got status=%q err=%q cores=%d",
			storedNode.FrpsStatus, storedNode.FrpsError, storedNode.CPUCores)
	}

	nodeAgent.Logs.Append("info", "e2e-log-sentinel")
	nodeLogs, err := svc.FetchNodeLogs(nd.ID, 50)
	if err != nil {
		t.Fatalf("FetchNodeLogs RPC failed: %v", err)
	}
	foundSentinel := false
	for _, entry := range nodeLogs {
		if strings.Contains(entry.Message, "e2e-log-sentinel") {
			foundSentinel = true
			break
		}
	}
	if !foundSentinel {
		t.Fatalf("FetchNodeLogs did not return expected log sentinel; got %d entries", len(nodeLogs))
	}

	// 4. Start local backend HTTP service behind the client
	localBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("MOFRP_E2E_OK:" + r.Host))
	}))
	defer localBackend.Close()
	localPort := localBackend.Listener.Addr().(*net.TCPAddr).Port

	// 5. Create account-scoped TCP tunnel BEFORE any client logs in (no ClientID required!)
	tcpTunnel, err := svc.CreateTunnel(&admin, service.TunnelInput{
		NodeID:     nd.ID,
		Name:       "e2e-tcp",
		Protocol:   "tcp",
		LocalIP:    "127.0.0.1",
		LocalPort:  localPort,
		RemotePort: remotePort,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateTunnel TCP (account-scoped): %v", err)
	}

	// 6. Start mofrp-client via account password login -> automatically receives account tunnels!
	sessionFile := filepath.Join(t.TempDir(), "session.json")
	eng := client.NewEngine(sessionFile)
	defer eng.Stop()

	sess, err := eng.Login(masterHTTP.URL, "admin", "admin12345", "E2E-Desktop", 0)
	if err != nil {
		t.Fatalf("client Login failed: %v", err)
	}

	// Wait for client WS online
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !h.IsClientOnline(sess.ClientID) {
		time.Sleep(100 * time.Millisecond)
	}
	if !h.IsClientOnline(sess.ClientID) {
		t.Fatal("client failed to connect control WS")
	}

	// Poll until TCP forwarded port answers with backend response
	httpClient := &http.Client{Timeout: 2 * time.Second}
	var tcpOK bool
	deadline = time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d/", remotePort))
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if strings.HasPrefix(string(b), "MOFRP_E2E_OK:") {
				tcpOK = true
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !tcpOK {
		t.Fatalf("TCP tunnel forwarding did not become ready on port %d; logs: %+v", remotePort, eng.Logs.Snapshot())
	}

	// Verify client SnapshotStatuses reports "running" (not stuck in "connecting")
	var tcpStatusRunning bool
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, st := range eng.Pool.SnapshotStatuses() {
			if st.TunnelID == tcpTunnel.ID && st.Status == "running" {
				tcpStatusRunning = true
				break
			}
		}
		if tcpStatusRunning {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !tcpStatusRunning {
		t.Fatalf("expected TCP tunnel status to be running, got: %+v", eng.Pool.SnapshotStatuses())
	}

	// 7. Hot-add account-scoped HTTP wildcard subdomain tunnel on Master -> verify UpdateAllConfigurer in-memory hot reload!
	httpTunnel, err := svc.CreateTunnel(&admin, service.TunnelInput{
		NodeID:    nd.ID,
		Name:      "e2e-http",
		Protocol:  "http",
		LocalIP:   "127.0.0.1",
		LocalPort: localPort,
		SubDomain: "demo",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateTunnel HTTP: %v", err)
	}

	var httpOK bool
	deadline = time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/", vhostHTTPPort), nil)
		req.Host = "demo.localtest.me"
		resp, err := httpClient.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.Contains(string(b), "MOFRP_E2E_OK:demo.localtest.me") {
				httpOK = true
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !httpOK {
		t.Fatalf("HTTP wildcard subdomain hot-reload tunnel did not respond; logs: %+v", eng.Logs.Snapshot())
	}

	// Verify both tunnels report "running" in SnapshotStatuses
	runningByID := make(map[uint]string)
	for _, st := range eng.Pool.SnapshotStatuses() {
		runningByID[st.TunnelID] = st.Status
	}
	if runningByID[tcpTunnel.ID] != "running" || runningByID[httpTunnel.ID] != "running" {
		t.Fatalf("expected both tunnels running, got: %+v", runningByID)
	}

	// 8. Restart node agent -> verify client refreshes one-time connect token on frp reconnect
	// and recovers TCP forwarding + "running" status automatically.
	nodeCancel()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && h.IsNodeOnline(nd.ID) {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond)

	nodeAgent2, err := node.NewAgent(masterHTTP.URL, nd.ID, nodeSecret)
	if err != nil {
		t.Fatalf("NewAgent restart: %v", err)
	}
	nodeCtx2, nodeCancel2 := context.WithCancel(context.Background())
	defer nodeCancel2()
	go func() {
		_ = nodeAgent2.Run(nodeCtx2)
	}()

	var reconnectedOK bool
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d/", remotePort))
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if strings.HasPrefix(string(b), "MOFRP_E2E_OK:") {
				for _, st := range eng.Pool.SnapshotStatuses() {
					if st.TunnelID == tcpTunnel.ID && st.Status == "running" {
						reconnectedOK = true
						break
					}
				}
				if reconnectedOK {
					break
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !reconnectedOK {
		t.Fatalf("client failed to reconnect with fresh token after node restart; statuses=%+v logs=%+v",
			eng.Pool.SnapshotStatuses(), eng.Logs.Snapshot())
	}
}

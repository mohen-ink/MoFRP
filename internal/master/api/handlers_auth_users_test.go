package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"mofrp/internal/client"
	"mofrp/internal/master/hub"
	"mofrp/internal/master/service"
	"mofrp/internal/master/store"
)

func setupTestAPIServer(t *testing.T) (*Server, http.Handler, *store.User, string) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if _, _, err := st.EnsureAdmin("admin", "admin123"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}
	var admin store.User
	if err := st.DB.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("load admin: %v", err)
	}
	h := hub.NewHub("test-token-secret", 2*time.Second)
	svc := service.NewMasterService(st, h, "test-jwt-secret")
	srv := NewServer(svc, true)
	tok, err := svc.IssueJWT(&admin)
	if err != nil {
		t.Fatalf("issue jwt: %v", err)
	}
	return srv, srv.Engine(), &admin, tok
}

func doJSONReq(t *testing.T, handler http.Handler, method, path, token string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func TestAdminSelfDemotionAndLastAdminProtection(t *testing.T) {
	srv, handler, admin, adminTok := setupTestAPIServer(t)

	// 1. Admin cannot demote themselves to user
	rr := doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", admin.ID), adminTok, map[string]any{
		"role": store.RoleUser,
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when admin demotes self, got %d: %s", rr.Code, rr.Body.String())
	}
	var reloaded store.User
	srv.Svc.Store.DB.First(&reloaded, admin.ID)
	if reloaded.Role != store.RoleAdmin {
		t.Fatalf("admin role should remain admin, got %s", reloaded.Role)
	}

	// 2. Admin cannot disable or delete themselves
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", admin.ID), adminTok, map[string]any{
		"status": store.UserStatusDisabled,
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when admin disables self, got %d", rr.Code)
	}
	rr = doJSONReq(t, handler, http.MethodDelete, fmt.Sprintf("/api/users/%d", admin.ID), adminTok, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when admin deletes self, got %d", rr.Code)
	}

	// 3. Create a second admin
	rr = doJSONReq(t, handler, http.MethodPost, "/api/users", adminTok, map[string]any{
		"username": "admin2",
		"password": "password123",
		"role":     store.RoleAdmin,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create second admin failed: %d %s", rr.Code, rr.Body.String())
	}
	var createdResp struct {
		User store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &createdResp)
	admin2 := createdResp.User

	// 4. Even with a second admin, admin1 still cannot demote themselves
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", admin.ID), adminTok, map[string]any{
		"role": store.RoleUser,
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when admin1 demotes self even with admin2, got %d", rr.Code)
	}

	// 5. Admin1 CAN demote admin2 (since admin1 remains active admin)
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", admin2.ID), adminTok, map[string]any{
		"role": store.RoleUser,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 when admin1 demotes admin2, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestUsernameModification(t *testing.T) {
	srv, handler, admin, adminTok := setupTestAPIServer(t)

	// Create a normal user
	rr := doJSONReq(t, handler, http.MethodPost, "/api/users", adminTok, map[string]any{
		"username": "alice",
		"password": "password123",
		"role":     store.RoleUser,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create alice failed: %d %s", rr.Code, rr.Body.String())
	}
	var aliceResp struct {
		User store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &aliceResp)
	alice := aliceResp.User

	// Admin renames alice -> alice_new
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", alice.ID), adminTok, map[string]any{
		"username": "alice_new",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("admin rename alice failed: %d %s", rr.Code, rr.Body.String())
	}

	// Duplicate username rejected with 409
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", alice.ID), adminTok, map[string]any{
		"username": "admin",
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate username, got %d: %s", rr.Code, rr.Body.String())
	}

	// Short username rejected with 400
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", alice.ID), adminTok, map[string]any{
		"username": "ab",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short username, got %d", rr.Code)
	}

	// Alice logs in with new username and renames herself via /api/auth/profile
	rr = doJSONReq(t, handler, http.MethodPost, "/api/auth/login", "", map[string]any{
		"username": "alice_new",
		"password": "password123",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("login with renamed username failed: %d %s", rr.Code, rr.Body.String())
	}
	var loginResp struct {
		Token string     `json:"token"`
		User  store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &loginResp)

	rr = doJSONReq(t, handler, http.MethodPut, "/api/auth/profile", loginResp.Token, map[string]any{
		"username": "alice_self",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("self rename failed: %d %s", rr.Code, rr.Body.String())
	}
	var profileResp struct {
		Token string     `json:"token"`
		User  store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &profileResp)
	if profileResp.User.Username != "alice_self" || profileResp.Token == "" {
		t.Fatalf("unexpected profile response: %+v", profileResp)
	}

	// Self rename to existing username rejected
	rr = doJSONReq(t, handler, http.MethodPut, "/api/auth/profile", profileResp.Token, map[string]any{
		"username": "admin",
	})
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 for self duplicate username, got %d", rr.Code)
	}

	// Admin renames self via PUT /api/users/:id -> receives updated user and fresh token
	rr = doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", admin.ID), adminTok, map[string]any{
		"username": "superadmin",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("admin self rename failed: %d %s", rr.Code, rr.Body.String())
	}
	var selfAdminResp struct {
		Token string     `json:"token"`
		User  store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &selfAdminResp)
	if selfAdminResp.User.Username != "superadmin" || selfAdminResp.Token == "" {
		t.Fatalf("unexpected admin self rename response: %+v", selfAdminResp)
	}
	var dbAdmin store.User
	srv.Svc.Store.DB.First(&dbAdmin, admin.ID)
	if dbAdmin.Username != "superadmin" {
		t.Fatalf("expected DB username superadmin, got %s", dbAdmin.Username)
	}
}

func TestUpdateProxySettingsAPI(t *testing.T) {
	_, handler, _, adminTok := setupTestAPIServer(t)

	// Invalid proxy URLs rejected
	for _, bad := range []string{"127.0.0.1:7890", "ftp://127.0.0.1:21", "http://"} {
		rr := doJSONReq(t, handler, http.MethodPut, "/api/settings", adminTok, map[string]any{
			"update_proxy_url": bad,
		})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid proxy %q, got %d: %s", bad, rr.Code, rr.Body.String())
		}
	}

	// Valid proxy URL persisted and returned by /api/settings and /api/system/version
	rr := doJSONReq(t, handler, http.MethodPut, "/api/settings", adminTok, map[string]any{
		"update_proxy_url": "socks5://127.0.0.1:1080",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid socks5 proxy, got %d: %s", rr.Code, rr.Body.String())
	}

	rr = doJSONReq(t, handler, http.MethodGet, "/api/system/version", adminTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("get system version failed: %d", rr.Code)
	}
	var verResp struct {
		UpdateProxyURL string `json:"update_proxy_url"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &verResp)
	if verResp.UpdateProxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("expected persisted proxy url, got %q", verResp.UpdateProxyURL)
	}

	// Clearing proxy URL with empty string works
	rr = doJSONReq(t, handler, http.MethodPut, "/api/settings", adminTok, map[string]any{
		"update_proxy_url": "",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("clearing proxy url failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doJSONReq(t, handler, http.MethodGet, "/api/settings", adminTok, nil)
	var cfgResp struct {
		Settings store.SystemSetting `json:"settings"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &cfgResp)
	if cfgResp.Settings.UpdateProxyURL != "" {
		t.Fatalf("expected cleared proxy url, got %q", cfgResp.Settings.UpdateProxyURL)
	}

	// Invalid proxy_url query param on check update returns 400
	rr = doJSONReq(t, handler, http.MethodGet, "/api/system/update/check?proxy_url=ftp://bad", adminTok, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on check update with invalid proxy_url, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAccountScopedTunnelsWithoutClient(t *testing.T) {
	srv, handler, admin, adminTok := setupTestAPIServer(t)

	// Create a node (with NO clients registered in the system at all)
	nd, _, err := srv.Svc.CreateNode(admin.ID, admin.Username, service.NodeInput{
		Name:           "edge-1",
		Host:           "1.2.3.4",
		BindPort:       7000,
		AllowPorts:     "20000-20010",
		AllowProtocols: "tcp,udp,http,https",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// Create tunnel directly via Web API without any client_id or existing client
	rr := doJSONReq(t, handler, http.MethodPost, "/api/tunnels", adminTok, map[string]any{
		"node_id":     nd.ID,
		"name":        "web-created-ssh",
		"protocol":    "tcp",
		"local_ip":    "127.0.0.1",
		"local_port":  22,
		"remote_port": 20001,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating tunnel without client, got %d: %s", rr.Code, rr.Body.String())
	}
	var createResp struct {
		Tunnel store.Tunnel `json:"tunnel"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &createResp)
	if createResp.Tunnel.UserID != admin.ID || createResp.Tunnel.ClientID != 0 {
		t.Fatalf("expected account-scoped tunnel (user_id=%d, client_id=0), got %+v", admin.ID, createResp.Tunnel)
	}

	// Register a client and then delete it; account tunnels must remain intact
	_, cl, _, err := srv.Svc.ClientLogin("admin", "admin123", "Laptop", "uid-lap", "windows/amd64", "v0.1.2", "127.0.0.1", 0)
	if err != nil {
		t.Fatalf("ClientLogin: %v", err)
	}
	rr = doJSONReq(t, handler, http.MethodDelete, fmt.Sprintf("/api/clients/%d", cl.ID), adminTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("delete client failed: %d %s", rr.Code, rr.Body.String())
	}

	rr = doJSONReq(t, handler, http.MethodGet, "/api/tunnels?mine=1", adminTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list tunnels failed: %d", rr.Code)
	}
	var listResp struct {
		Tunnels []store.Tunnel `json:"tunnels"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &listResp)
	if len(listResp.Tunnels) != 1 || listResp.Tunnels[0].ID != createResp.Tunnel.ID {
		t.Fatalf("expected tunnel to survive client deletion, got %+v", listResp.Tunnels)
	}
}

func TestUserLaunchCodeLoginAndRotation(t *testing.T) {
	_, handler, _, adminTok := setupTestAPIServer(t)
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	// Create normal user bob
	rr := doJSONReq(t, handler, http.MethodPost, "/api/users", adminTok, map[string]any{
		"username": "bob",
		"password": "password123",
		"role":     store.RoleUser,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create bob failed: %d %s", rr.Code, rr.Body.String())
	}
	var bobResp struct {
		User store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &bobResp)
	bob := bobResp.User

	// Generate launch code #1 for bob pointing to httpSrv.URL
	rr = doJSONReq(t, handler, http.MethodPost, fmt.Sprintf("/api/users/%d/launch-code", bob.ID), adminTok, map[string]any{
		"master_url": httpSrv.URL,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("generate launch code failed: %d %s", rr.Code, rr.Body.String())
	}
	var lc1 struct {
		LaunchCode string `json:"launch_code"`
		MasterURL  string `json:"master_url"`
		Username   string `json:"username"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &lc1)
	if lc1.LaunchCode == "" || lc1.Username != "bob" {
		t.Fatalf("unexpected launch code response: %+v", lc1)
	}

	// Client logs in directly using launch code #1 (with extra whitespace/newlines to test tolerance)
	sess, err := client.LoginWithLaunchCode("  "+lc1.LaunchCode+"\n", "Bob-PC", "", 0)
	if err != nil {
		t.Fatalf("LoginWithLaunchCode failed: %v", err)
	}
	if sess.Username != "bob" || sess.MasterURL != httpSrv.URL || sess.ClientID == 0 || sess.DeviceSessionToken == "" {
		t.Fatalf("unexpected session from launch code: %+v", sess)
	}

	// Rotate launch code -> code #1 must immediately fail, code #2 must succeed
	rr = doJSONReq(t, handler, http.MethodPost, fmt.Sprintf("/api/users/%d/launch-code", bob.ID), adminTok, map[string]any{
		"master_url": httpSrv.URL,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("rotate launch code failed: %d %s", rr.Code, rr.Body.String())
	}
	var lc2 struct {
		LaunchCode string `json:"launch_code"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &lc2)

	if _, err := client.LoginWithLaunchCode(lc1.LaunchCode, "Old-PC", "", 0); err == nil {
		t.Fatal("expected rotated-out launch code #1 to fail")
	}
	if _, err := client.LoginWithLaunchCode(lc2.LaunchCode, "New-PC", "", 0); err != nil {
		t.Fatalf("expected new launch code #2 to succeed, got: %v", err)
	}
}

func TestClientRefreshJWT(t *testing.T) {
	srv, handler, _, adminTok := setupTestAPIServer(t)
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	sess, err := client.LoginWithPassword(httpSrv.URL, "admin", "admin123", "Refresh-PC", "uid-refresh-1", 0)
	if err != nil {
		t.Fatalf("LoginWithPassword: %v", err)
	}

	// Valid device_session_token refreshes JWT
	refreshed, err := client.RefreshClientJWT(httpSrv.URL, sess.DeviceSessionToken)
	if err != nil {
		t.Fatalf("RefreshClientJWT: %v", err)
	}
	if refreshed.JWTToken == "" || refreshed.Username != "admin" {
		t.Fatalf("unexpected refresh result: %+v", refreshed)
	}

	// Refreshed JWT works on authenticated API
	rr := doJSONReq(t, handler, http.MethodGet, "/api/nodes", refreshed.JWTToken, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 with refreshed JWT, got %d: %s", rr.Code, rr.Body.String())
	}

	// Missing / invalid token rejected with 401
	rr = doJSONReq(t, handler, http.MethodPost, "/api/auth/client-refresh", "", map[string]any{})
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing token, got %d", rr.Code)
	}

	// Revoke device session -> refresh must fail with 401
	rr = doJSONReq(t, handler, http.MethodPost, fmt.Sprintf("/api/clients/%d/revoke", sess.ClientID), adminTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("revoke client failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doJSONReq(t, handler, http.MethodPost, "/api/auth/client-refresh", "", map[string]any{
		"device_session_token": sess.DeviceSessionToken,
	})
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revoke, got %d: %s", rr.Code, rr.Body.String())
	}
	_ = srv
}

func TestDuplicateClientDisplacesOldInstanceWithoutPingPong(t *testing.T) {
	_, handler, _, _ := setupTestAPIServer(t)
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	sess, err := client.LoginWithPassword(httpSrv.URL, "admin", "admin123", "Dup-PC", "uid-dup-1", 0)
	if err != nil {
		t.Fatalf("LoginWithPassword: %v", err)
	}

	tmpDir := t.TempDir()
	sessPath1 := filepath.Join(tmpDir, "s1.json")
	sessPath2 := filepath.Join(tmpDir, "s2.json")
	if err := client.SaveSession(sessPath1, sess); err != nil {
		t.Fatalf("SaveSession 1: %v", err)
	}
	if err := client.SaveSession(sessPath2, sess); err != nil {
		t.Fatalf("SaveSession 2: %v", err)
	}

	eng1 := client.NewEngine(sessPath1)
	defer eng1.Stop()
	eng1.Start()

	waitUntil := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitUntil("eng1 connected", func() bool { return eng1.State().Connected })

	// Start second engine sharing the exact same device session
	eng2 := client.NewEngine(sessPath2)
	defer eng2.Stop()
	eng2.Start()

	waitUntil("eng2 connected", func() bool { return eng2.State().Connected })
	waitUntil("eng1 displaced", func() bool {
		st := eng1.State()
		return st.Displaced && !st.Connected && st.LoggedIn
	})

	// eng1.Done() must close when displaced so CLI mode exits cleanly
	select {
	case <-eng1.Done():
	case <-time.After(time.Second):
		t.Fatal("expected eng1.Done() to be closed after displacement")
	}

	// Ensure eng1 does not ping-pong back and kick eng2
	time.Sleep(300 * time.Millisecond)
	if !eng2.State().Connected || eng2.State().Displaced {
		t.Fatalf("expected eng2 to stay stably connected, got %+v", eng2.State())
	}

	// Manual Reconnect on eng1 should take over and displace eng2
	if err := eng1.Reconnect(); err != nil {
		t.Fatalf("eng1.Reconnect: %v", err)
	}
	waitUntil("eng1 reconnected", func() bool {
		st := eng1.State()
		return st.Connected && !st.Displaced
	})
	waitUntil("eng2 displaced", func() bool {
		st := eng2.State()
		return st.Displaced && !st.Connected
	})
}

func TestDashboardQuotaAndTrafficRanges(t *testing.T) {
	srv, handler, admin, adminTok := setupTestAPIServer(t)

	// Create normal user with explicit quotas
	rr := doJSONReq(t, handler, http.MethodPost, "/api/users", adminTok, map[string]any{
		"username":            "quotauser",
		"password":            "password123",
		"role":                store.RoleUser,
		"max_tunnels":         5,
		"max_bandwidth_mbps":  50,
		"traffic_quota_bytes": int64(10 * 1024 * 1024 * 1024),
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create quotauser failed: %d %s", rr.Code, rr.Body.String())
	}
	var userResp struct {
		User store.User `json:"user"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &userResp)
	qu := userResp.User
	userTok, err := srv.Svc.IssueJWT(&qu)
	if err != nil {
		t.Fatalf("IssueJWT: %v", err)
	}

	// Seed node + tunnels (1 for admin, 2 for quotauser)
	node := store.Node{Name: "n1", Host: "127.0.0.1", BindPort: 7000, Status: store.NodeStatusOnline, IsPublic: true}
	if err := srv.Svc.Store.DB.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	tAdmin := store.Tunnel{UserID: admin.ID, NodeID: node.ID, Name: "a1", ProxyName: "t_a1", Protocol: "tcp", LocalPort: 80, RemotePort: 10001}
	tU1 := store.Tunnel{UserID: qu.ID, NodeID: node.ID, Name: "u1", ProxyName: "t_u1", Protocol: "tcp", LocalPort: 81, RemotePort: 10002}
	tU2 := store.Tunnel{UserID: qu.ID, NodeID: node.ID, Name: "u2", ProxyName: "t_u2", Protocol: "tcp", LocalPort: 82, RemotePort: 10003}
	for _, tun := range []*store.Tunnel{&tAdmin, &tU1, &tU2} {
		if err := srv.Svc.Store.DB.Create(tun).Error; err != nil {
			t.Fatalf("create tunnel: %v", err)
		}
	}

	// Seed traffic hourly buckets across multiple days/months
	nowHour := time.Now().UTC().Truncate(time.Hour)
	srv.Svc.Store.DB.Model(&store.User{}).Where("id = ?", qu.ID).Update("traffic_used_bytes", 3000)
	buckets := []store.TrafficHourly{
		{BucketHour: nowHour.Add(-2 * time.Hour), UserID: qu.ID, NodeID: node.ID, TunnelID: tU1.ID, BytesIn: 1000, BytesOut: 500},
		{BucketHour: nowHour.Add(-72 * time.Hour), UserID: qu.ID, NodeID: node.ID, TunnelID: tU1.ID, BytesIn: 2000, BytesOut: 1000},
		{BucketHour: nowHour.Add(-2 * time.Hour), UserID: admin.ID, NodeID: node.ID, TunnelID: tAdmin.ID, BytesIn: 400, BytesOut: 100},
	}
	for _, b := range buckets {
		if err := srv.Svc.Store.DB.Create(&b).Error; err != nil {
			t.Fatalf("create traffic bucket: %v", err)
		}
	}

	type dashResp struct {
		Tunnels         struct{ Total int64 `json:"total"` } `json:"tunnels"`
		Traffic24hIn    int64                                `json:"traffic_24h_in"`
		Traffic24hOut   int64                                `json:"traffic_24h_out"`
		TrafficRangeIn  int64                                `json:"traffic_range_in"`
		TrafficRangeOut int64                                `json:"traffic_range_out"`
		TrafficRange    struct {
			Preset      string `json:"preset"`
			Granularity string `json:"granularity"`
		} `json:"traffic_range"`
		TrafficSeries []struct {
			Hour     string `json:"hour"`
			BytesIn  int64  `json:"bytes_in"`
			BytesOut int64  `json:"bytes_out"`
		} `json:"traffic_series"`
		UserQuota struct {
			MaxTunnels        int   `json:"max_tunnels"`
			UsedTunnels       int64 `json:"used_tunnels"`
			MaxBandwidthMbps  int   `json:"max_bandwidth_mbps"`
			TrafficQuotaBytes int64 `json:"traffic_quota_bytes"`
			TrafficUsedBytes  int64 `json:"traffic_used_bytes"`
		} `json:"user_quota"`
	}

	// 1. Normal user sees own quota and 6h hourly traffic
	rr = doJSONReq(t, handler, http.MethodGet, "/api/dashboard?range=6h&tz_offset=0", userTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("user 6h dashboard failed: %d %s", rr.Code, rr.Body.String())
	}
	var u6h dashResp
	_ = json.Unmarshal(rr.Body.Bytes(), &u6h)
	if u6h.UserQuota.MaxTunnels != 5 || u6h.UserQuota.UsedTunnels != 2 || u6h.UserQuota.MaxBandwidthMbps != 50 || u6h.UserQuota.TrafficUsedBytes != 3000 {
		t.Fatalf("unexpected user_quota: %+v", u6h.UserQuota)
	}
	if u6h.TrafficRange.Granularity != "hour" || len(u6h.TrafficSeries) != 6 {
		t.Fatalf("expected 6 hourly points, got gran=%s len=%d", u6h.TrafficRange.Granularity, len(u6h.TrafficSeries))
	}
	if u6h.TrafficRangeIn != 1000 || u6h.TrafficRangeOut != 500 {
		t.Fatalf("expected user 6h traffic 1000/500, got %d/%d", u6h.TrafficRangeIn, u6h.TrafficRangeOut)
	}

	// 2. Admin sees global tunnels (3) but own used_tunnels (1), and 7d daily traffic (all users)
	rr = doJSONReq(t, handler, http.MethodGet, "/api/dashboard?range=7d&tz_offset=0", adminTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin 7d dashboard failed: %d %s", rr.Code, rr.Body.String())
	}
	var a7d dashResp
	_ = json.Unmarshal(rr.Body.Bytes(), &a7d)
	if a7d.Tunnels.Total != 3 || a7d.UserQuota.UsedTunnels != 1 {
		t.Fatalf("expected admin global tunnels=3 and own used_tunnels=1, got %d / %d", a7d.Tunnels.Total, a7d.UserQuota.UsedTunnels)
	}
	if a7d.TrafficRange.Granularity != "day" || len(a7d.TrafficSeries) != 7 {
		t.Fatalf("expected 7 daily points, got gran=%s len=%d", a7d.TrafficRange.Granularity, len(a7d.TrafficSeries))
	}
	if a7d.TrafficRangeIn != 3400 || a7d.TrafficRangeOut != 1600 {
		t.Fatalf("expected admin 7d traffic 3400/1600, got %d/%d", a7d.TrafficRangeIn, a7d.TrafficRangeOut)
	}
	if a7d.Traffic24hIn != 1400 || a7d.Traffic24hOut != 600 {
		t.Fatalf("expected accurate 24h traffic 1400/600 alongside 7d, got %d/%d", a7d.Traffic24hIn, a7d.Traffic24hOut)
	}

	// 3. Custom long range (>180 days) switches to monthly granularity
	cStart := nowHour.AddDate(0, -7, 0).Format(time.RFC3339)
	cEnd := nowHour.Format(time.RFC3339)
	rr = doJSONReq(t, handler, http.MethodGet, fmt.Sprintf("/api/dashboard?range=custom&start=%s&end=%s&tz_offset=0", cStart, cEnd), userTok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("custom monthly dashboard failed: %d %s", rr.Code, rr.Body.String())
	}
	var cLong dashResp
	_ = json.Unmarshal(rr.Body.Bytes(), &cLong)
	if cLong.TrafficRange.Granularity != "month" || len(cLong.TrafficSeries) < 7 {
		t.Fatalf("expected monthly granularity with >=7 points, got gran=%s len=%d", cLong.TrafficRange.Granularity, len(cLong.TrafficSeries))
	}

	// 4. Invalid custom ranges rejected with 400
	rr = doJSONReq(t, handler, http.MethodGet, fmt.Sprintf("/api/dashboard?range=custom&start=%s&end=%s", cEnd, cStart), userTok, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when end < start, got %d", rr.Code)
	}
	tooLongStart := nowHour.AddDate(-2, 0, 0).Format(time.RFC3339)
	rr = doJSONReq(t, handler, http.MethodGet, fmt.Sprintf("/api/dashboard?range=custom&start=%s&end=%s", tooLongStart, cEnd), userTok, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when span > 366d, got %d", rr.Code)
	}
	rr = doJSONReq(t, handler, http.MethodGet, "/api/dashboard?range=unknown", userTok, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown preset, got %d", rr.Code)
	}
}

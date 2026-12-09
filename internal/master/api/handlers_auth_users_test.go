package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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

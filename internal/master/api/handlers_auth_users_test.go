package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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

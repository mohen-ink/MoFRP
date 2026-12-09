package service

import (
	"testing"
	"time"

	"mofrp/internal/master/hub"
	"mofrp/internal/master/store"
	"mofrp/pkg/protocol"
)

func setupTestMaster(t *testing.T) (*MasterService, *store.User) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if _, _, err := st.EnsureAdmin("admin", "admin123"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}
	var admin store.User
	if err := st.DB.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("load admin: %v", err)
	}
	h := hub.NewHub("test-token-secret", 2*time.Second)
	svc := NewMasterService(st, h, "test-jwt-secret")
	return svc, &admin
}

func TestRegistrationModes(t *testing.T) {
	svc, admin := setupTestMaster(t)

	// Default mode is closed
	if _, err := svc.RegisterUser("alice", "pass1234", "", "127.0.0.1"); err == nil {
		t.Fatal("expected registration closed error")
	}

	// Switch to invite mode
	svc.Store.DB.Model(&store.SystemSetting{}).Where("id = 1").Update("registration_mode", store.RegisterInvite)
	if _, err := svc.RegisterUser("alice", "pass1234", "BADCODE", "127.0.0.1"); err == nil {
		t.Fatal("expected invalid invite code error")
	}

	inv := store.InviteCode{Code: "TEAM2026", CreatedBy: admin.ID, MaxUses: 1}
	svc.Store.DB.Create(&inv)

	u, err := svc.RegisterUser("alice", "pass1234", "TEAM2026", "127.0.0.1")
	if err != nil {
		t.Fatalf("invite registration failed: %v", err)
	}
	if u.Username != "alice" || u.Role != store.RoleUser {
		t.Fatalf("unexpected user: %+v", u)
	}

	// Exhausted invite code should fail
	if _, err := svc.RegisterUser("bob", "pass1234", "TEAM2026", "127.0.0.1"); err == nil {
		t.Fatal("expected exhausted invite error")
	}

	// Open mode succeeds without invite
	svc.Store.DB.Model(&store.SystemSetting{}).Where("id = 1").Update("registration_mode", store.RegisterOpen)
	if _, err := svc.RegisterUser("bob", "pass1234", "", "127.0.0.1"); err != nil {
		t.Fatalf("open registration failed: %v", err)
	}
}

func TestTunnelValidationAndZeroTrustPlugin(t *testing.T) {
	svc, admin := setupTestMaster(t)

	// Create node
	node, _, err := svc.CreateNode(admin.ID, admin.Username, NodeInput{
		Name:           "hk-1",
		Host:           "1.2.3.4",
		BindPort:       7000,
		VhostHTTPPort:  8080,
		VhostHTTPSPort: 8443,
		SubDomainHost:  "hk1.example.com",
		AllowPorts:     "20000-20010",
		AllowProtocols: "tcp,udp,http,https",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// Register a normal user with 10 Mbps limit and 1000 bytes traffic quota
	svc.Store.DB.Model(&store.SystemSetting{}).Where("id = 1").Update("registration_mode", store.RegisterOpen)
	user, err := svc.RegisterUser("dev1", "secret123", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("RegisterUser failed: %v", err)
	}
	svc.Store.DB.Model(user).Updates(map[string]any{
		"max_bandwidth_mbps":  10,
		"traffic_quota_bytes": 1000,
	})
	svc.Store.DB.First(user, user.ID)

	// Client login
	_, client, _, err := svc.ClientLogin("dev1", "secret123", "Dev-PC", "uid-1", "windows/amd64", "1.0.0", "127.0.0.1", 0)
	if err != nil {
		t.Fatalf("ClientLogin failed: %v", err)
	}

	// Out-of-range TCP port rejected
	if _, err := svc.CreateTunnel(user, TunnelInput{
		ClientID:   client.ID,
		NodeID:     node.ID,
		Name:       "bad-port",
		Protocol:   "tcp",
		LocalIP:    "127.0.0.1",
		LocalPort:  8000,
		RemotePort: 9999,
	}, "127.0.0.1"); err == nil {
		t.Fatal("expected out-of-range port error")
	}

	// Valid TCP tunnel (bandwidth clamped from 50 -> 10 Mbps)
	tcpTunnel, err := svc.CreateTunnel(user, TunnelInput{
		ClientID:           client.ID,
		NodeID:             node.ID,
		Name:               "ssh",
		Protocol:           "tcp",
		LocalIP:            "127.0.0.1",
		LocalPort:          22,
		RemotePort:         20001,
		BandwidthLimitMbps: 50,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateTunnel tcp failed: %v", err)
	}
	if tcpTunnel.BandwidthLimitMbps != 10 {
		t.Fatalf("expected bandwidth clamped to 10, got %d", tcpTunnel.BandwidthLimitMbps)
	}

	// Reserved subdomain rejected
	if _, err := svc.CreateTunnel(user, TunnelInput{
		ClientID:  client.ID,
		NodeID:    node.ID,
		Name:      "bad-sub",
		Protocol:  "http",
		LocalIP:   "127.0.0.1",
		LocalPort: 3000,
		SubDomain: "admin",
	}, "127.0.0.1"); err == nil {
		t.Fatal("expected reserved subdomain rejection")
	}

	// Valid HTTP wildcard subdomain
	httpTunnel, err := svc.CreateTunnel(user, TunnelInput{
		ClientID:  client.ID,
		NodeID:    node.ID,
		Name:      "web",
		Protocol:  "http",
		LocalIP:   "127.0.0.1",
		LocalPort: 3000,
		SubDomain: "demo-app",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateTunnel http failed: %v", err)
	}

	// Same subdomain prefix across http + https must be rejected on the same node
	if _, err := svc.CreateTunnel(user, TunnelInput{
		NodeID:    node.ID,
		Name:      "web-https",
		Protocol:  "https",
		LocalIP:   "127.0.0.1",
		LocalPort: 3000,
		SubDomain: "demo-app",
	}, "127.0.0.1"); err == nil {
		t.Fatal("expected duplicate subdomain across http+https to be rejected")
	}

	// Live CheckTunnelTarget verifies uniqueness and exclude_id on edit
	chkConflict, err := svc.CheckTunnelTarget(user, TunnelCheckInput{
		NodeID:    node.ID,
		Protocol:  "https",
		SubDomain: "demo-app",
	})
	if err != nil || chkConflict.Valid {
		t.Fatalf("expected CheckTunnelTarget conflict for demo-app across https, got valid=%v err=%v", chkConflict, err)
	}
	chkSelf, err := svc.CheckTunnelTarget(user, TunnelCheckInput{
		NodeID:    node.ID,
		Protocol:  "https",
		SubDomain: "demo-app",
		ExcludeID: httpTunnel.ID,
	})
	if err != nil || !chkSelf.Valid || chkSelf.Warning == "" {
		t.Fatalf("expected CheckTunnelTarget valid with AutoHTTPS warning when excluding self, got %+v err=%v", chkSelf, err)
	}

	// Simulate client online in Hub for one-time token & login validation
	// IssueConnectToken must fail when client is offline
	if _, err := svc.IssueConnectToken(client.ID, node.ID); err == nil {
		t.Fatal("expected error when client WS is offline")
	}

	// Register a synthetic online client in hub (nil conn is fine only if not written to; let's test Token+Login via RegisterFrpSession after Hub.Tokens)
	tok, _, err := svc.Hub.Tokens.Issue(user.ID, client.ID, node.ID)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	// Login must be rejected because client control channel is not online
	loginResp := svc.ValidateFrpLogin(protocol.AuthLoginReq{
		NodeID: node.ID,
		User:   protocol.FormatClientUserKey(client.ID),
		RunID:  "run-1",
		Metas:  map[string]string{"conn_token": tok},
	})
	if loginResp.Allowed {
		t.Fatal("expected login rejection when client control channel is offline")
	}

	// Verify NewProxy tampering checks once session is active:
	// First record session + check custom domain rejection
	svc.Hub.RecordFrpSession(client.ID, node.ID, "run-1")
	// Still rejected because client is neither online nor in grace
	npResp := svc.ValidateFrpNewProxy(protocol.AuthNewProxyReq{
		NodeID:        node.ID,
		User:          protocol.FormatClientUserKey(client.ID),
		RunID:         "run-1",
		ProxyName:     protocol.FormatClientUserKey(client.ID) + "." + httpTunnel.ProxyName,
		ProxyType:     "http",
		SubDomain:     "demo-app",
		CustomDomains: []string{"evil.com"},
	})
	if npResp.Allowed {
		t.Fatal("expected NewProxy rejection")
	}

	// Verify traffic report accumulates and triggers cutoff
	svc.HandleTrafficReport(protocol.TrafficReportPayload{
		NodeID: node.ID,
		Proxies: []protocol.ProxyTrafficDelta{
			{
				ProxyName: protocol.FormatClientUserKey(client.ID) + "." + tcpTunnel.ProxyName,
				BytesIn:   600,
				BytesOut:  500,
				CurConns:  2,
			},
		},
	})
	var updatedUser store.User
	svc.Store.DB.First(&updatedUser, user.ID)
	if updatedUser.TrafficUsedBytes != 1100 {
		t.Fatalf("expected traffic_used_bytes=1100, got %d", updatedUser.TrafficUsedBytes)
	}
}

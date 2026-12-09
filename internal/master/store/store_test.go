package store

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestPersistedSecretsAcrossRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mofrp.db")

	st1, err := Open(dbPath)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}
	cfg1, err := st1.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings 1 failed: %v", err)
	}
	if len(cfg1.JWTSecret) < 32 || len(cfg1.TokenSecret) < 32 || len(cfg1.EncKey) < 32 {
		t.Fatalf("expected auto-generated secrets, got jwt=%d tok=%d enc=%d",
			len(cfg1.JWTSecret), len(cfg1.TokenSecret), len(cfg1.EncKey))
	}
	if cfg1.GitHubRepo != "mohen-ink/MoFRP" || cfg1.GitHubMirror != "https://ghfast.top/" || !cfg1.UseGitHubMirror {
		t.Fatalf("unexpected default update settings: %+v", cfg1)
	}
	sqlDB, _ := st1.DB.DB()
	_ = sqlDB.Close()

	// Re-open the same SQLite DB to verify persistence
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	sqlDB2, _ := st2.DB.DB()
	defer sqlDB2.Close()
	cfg2, err := st2.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings 2 failed: %v", err)
	}
	if cfg2.JWTSecret != cfg1.JWTSecret || cfg2.TokenSecret != cfg1.TokenSecret || cfg2.EncKey != cfg1.EncKey {
		t.Fatalf("secrets did not persist across restart")
	}
}

// TestMigrateLegacyNodeHTTPSColumns reproduces the v0.1.5 boot crash: older releases
// stored the HTTPS columns under GORM's mangled names (vhost_http_s_port / auto_http_s),
// and AutoMigrate could not add `vhost_https_port INTEGER NOT NULL` (no default) to a
// nodes table that already had rows, failing with "SQL logic error: Cannot add a NOT NULL
// column with default value NULL" and crash-looping master under systemd.
func TestMigrateLegacyNodeHTTPSColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-nodes.db")

	raw, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	rawDB, _ := raw.DB()
	legacyDDL := `CREATE TABLE nodes (
		id integer PRIMARY KEY AUTOINCREMENT,
		name text NOT NULL,
		host text NOT NULL,
		bind_port integer NOT NULL DEFAULT 7000,
		vhost_http_port integer NOT NULL,
		vhost_http_s_port integer NOT NULL,
		auto_http_s numeric NOT NULL DEFAULT false,
		secret_hash text NOT NULL,
		shared_token text NOT NULL
	);
	INSERT INTO nodes (name, host, vhost_http_port, vhost_http_s_port, auto_http_s, secret_hash, shared_token)
	VALUES ('legacy-node', '1.2.3.4', 80, 8443, 1, 'h', 't');`
	if err := raw.Exec(legacyDDL).Error; err != nil {
		_ = rawDB.Close()
		t.Fatalf("create legacy nodes table: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw sqlite: %v", err)
	}

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open legacy nodes db: %v", err)
	}
	sqlDB, _ := st.DB.DB()
	defer sqlDB.Close()

	var node Node
	if err := st.DB.First(&node, 1).Error; err != nil {
		t.Fatalf("load legacy node: %v", err)
	}
	if node.Name != "legacy-node" {
		t.Fatalf("legacy node lost during migration: %+v", node)
	}
	if node.VhostHTTPSPort != 8443 {
		t.Fatalf("expected vhost_https_port=8443 migrated from vhost_http_s_port, got %d", node.VhostHTTPSPort)
	}
	if !node.AutoHTTPS {
		t.Fatalf("expected auto_https=true migrated from auto_http_s")
	}
	if !tableHasColumn(st.DB, "nodes", "vhost_https_port") || !tableHasColumn(st.DB, "nodes", "auto_https") {
		t.Fatalf("expected vhost_https_port and auto_https columns to exist after migration")
	}
}

// TestMigratePartiallyMigratedNodeColumns covers the state left behind by the failed v0.1.5
// boot: AutoMigrate already added `auto_https` (it has a default) before dying on
// `vhost_https_port`, so both the legacy and the new columns exist. Values must be copied
// once and the legacy columns retired.
func TestMigratePartiallyMigratedNodeColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "partial-nodes.db")

	raw, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	rawDB, _ := raw.DB()
	legacyDDL := `CREATE TABLE nodes (
		id integer PRIMARY KEY AUTOINCREMENT,
		name text NOT NULL,
		host text NOT NULL,
		bind_port integer NOT NULL DEFAULT 7000,
		vhost_http_port integer NOT NULL,
		vhost_https_port integer NOT NULL DEFAULT 0,
		vhost_http_s_port integer NOT NULL,
		auto_https numeric NOT NULL DEFAULT false,
		auto_http_s numeric NOT NULL DEFAULT false,
		secret_hash text NOT NULL,
		shared_token text NOT NULL
	);
	INSERT INTO nodes (name, host, vhost_http_port, vhost_https_port, vhost_http_s_port, auto_https, auto_http_s, secret_hash, shared_token)
	VALUES ('partial-node', '1.2.3.4', 80, 0, 8443, 0, 1, 'h', 't');`
	if err := raw.Exec(legacyDDL).Error; err != nil {
		_ = rawDB.Close()
		t.Fatalf("create partially migrated nodes table: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw sqlite: %v", err)
	}

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open partially migrated db: %v", err)
	}
	sqlDB, _ := st.DB.DB()
	defer sqlDB.Close()

	var node Node
	if err := st.DB.First(&node, 1).Error; err != nil {
		t.Fatalf("load node: %v", err)
	}
	if node.VhostHTTPSPort != 8443 {
		t.Fatalf("expected vhost_https_port=8443 copied from vhost_http_s_port, got %d", node.VhostHTTPSPort)
	}
	if !node.AutoHTTPS {
		t.Fatalf("expected auto_https=true copied from auto_http_s")
	}
	if tableHasColumn(st.DB, "nodes", "vhost_http_s_port") || tableHasColumn(st.DB, "nodes", "auto_http_s") {
		t.Fatalf("legacy columns should be retired after migration")
	}

	// Re-opening must be a no-op for the copied values, so later UI changes stick.
	if err := st.DB.Model(&Node{}).Where("id = ?", node.ID).Update("auto_https", false).Error; err != nil {
		t.Fatalf("toggle auto_https: %v", err)
	}
	_ = sqlDB.Close()
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-open after migration: %v", err)
	}
	sqlDB2, _ := st2.DB.DB()
	defer sqlDB2.Close()
	var re Node
	if err := st2.DB.First(&re, node.ID).Error; err != nil {
		t.Fatalf("reload node: %v", err)
	}
	if re.AutoHTTPS {
		t.Fatalf("auto_https toggle was overwritten on the next boot")
	}
}

func TestMigrateDropLegacyTunnelClientFK(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	st1, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open initial: %v", err)
	}
	sqlDB1, _ := st1.DB.DB()
	closed1 := false
	defer func() {
		if !closed1 {
			_ = sqlDB1.Close()
		}
	}()
	if _, _, err := st1.EnsureAdmin("admin", "admin123"); err != nil {
		t.Fatalf("EnsureAdmin: %v", err)
	}
	var admin User
	st1.DB.First(&admin)
	node := Node{Name: "n1", Host: "1.2.3.4", SecretHash: "h", SharedToken: "t"}
	if err := st1.DB.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	client := Client{UserID: admin.ID, Name: "dev1", DeviceUID: "uid1"}
	if err := st1.DB.Create(&client).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	// Simulate legacy v0.1.0 tunnels table with FOREIGN KEY(client_id) REFERENCES clients(id)
	st1.DB.Exec("PRAGMA foreign_keys=OFF;")
	st1.DB.Exec("DROP TABLE tunnels;")
	legacyDDL := `CREATE TABLE tunnels (
		id integer PRIMARY KEY AUTOINCREMENT,
		user_id integer NOT NULL,
		client_id integer NOT NULL,
		node_id integer NOT NULL,
		name text NOT NULL,
		proxy_name text NOT NULL UNIQUE,
		protocol text NOT NULL,
		local_ip text NOT NULL DEFAULT '127.0.0.1',
		local_port integer NOT NULL,
		remote_port integer NOT NULL DEFAULT 0,
		sub_domain text,
		secret_key text,
		bandwidth_limit_mbps integer NOT NULL DEFAULT 0,
		enabled numeric NOT NULL DEFAULT true,
		run_status text NOT NULL DEFAULT 'stopped',
		last_error text,
		traffic_in_bytes integer NOT NULL DEFAULT 0,
		traffic_out_bytes integer NOT NULL DEFAULT 0,
		cur_conns integer NOT NULL DEFAULT 0,
		created_at datetime,
		updated_at datetime,
		CONSTRAINT fk_tunnels_client FOREIGN KEY (client_id) REFERENCES clients(id),
		CONSTRAINT fk_tunnels_node FOREIGN KEY (node_id) REFERENCES nodes(id),
		CONSTRAINT fk_tunnels_user FOREIGN KEY (user_id) REFERENCES users(id)
	);`
	if err := st1.DB.Exec(legacyDDL).Error; err != nil {
		t.Fatalf("create legacy tunnels table: %v", err)
	}
	if err := st1.DB.Create(&Tunnel{
		UserID:     admin.ID,
		ClientID:   client.ID,
		NodeID:     node.ID,
		Name:       "legacy-ssh",
		ProxyName:  "t_1",
		Protocol:   "tcp",
		LocalIP:    "127.0.0.1",
		LocalPort:  22,
		RemotePort: 10001,
		Enabled:    true,
	}).Error; err != nil {
		t.Fatalf("insert legacy tunnel: %v", err)
	}
	_ = sqlDB1.Close()
	closed1 = true

	// Re-open with Open(): migration must drop client FK and preserve existing tunnel
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-open after legacy setup: %v", err)
	}
	sqlDB2, _ := st2.DB.DB()
	defer sqlDB2.Close()

	var existing Tunnel
	if err := st2.DB.Where("proxy_name = ?", "t_1").First(&existing).Error; err != nil {
		t.Fatalf("legacy tunnel was lost during migration: %v", err)
	}
	if existing.Name != "legacy-ssh" {
		t.Fatalf("unexpected migrated tunnel: %+v", existing)
	}

	// Creating a new account-scoped tunnel with ClientID=0 must now succeed with foreign_keys=ON
	if err := st2.DB.Create(&Tunnel{
		UserID:     admin.ID,
		ClientID:   0,
		NodeID:     node.ID,
		Name:       "account-web",
		ProxyName:  "t_2",
		Protocol:   "http",
		LocalIP:    "127.0.0.1",
		LocalPort:  8080,
		SubDomain:  "app",
		Enabled:    true,
	}).Error; err != nil {
		t.Fatalf("create account-scoped tunnel after migration failed: %v", err)
	}
}

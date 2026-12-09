package store

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"mofrp/pkg/crypto"
)

const DefaultReservedSubdomains = "www,api,admin,master,panel,console,mail,smtp,ftp,ns1,ns2,cdn,static,assets,auth,login,ws,status,docs"

type Store struct {
	DB *gorm.DB
}

// Open initializes a pure-Go SQLite database with WAL mode and auto-migrates all tables.
func Open(dsn string) (*Store, error) {
	if dsn != ":memory:" && !strings.HasPrefix(dsn, "file:") {
		dir := filepath.Dir(dsn)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db dir: %w", err)
			}
		}
	}

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	// SQLite works best with a single writer pool or small pool + WAL + busy_timeout.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(time.Hour)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if err := db.Exec(p).Error; err != nil {
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	renamedAutoHTTPS := renameLegacyNodeHTTPSColumns(db)

	hasLegacyAutoHTTPS := tableHasColumn(db, "nodes", "auto_http_s") && !tableHasColumn(db, "nodes", "auto_https")
	hasLegacyHTTPSPort := tableHasColumn(db, "nodes", "vhost_http_s_port") && !tableHasColumn(db, "nodes", "vhost_https_port")

	if err := db.AutoMigrate(
		&SystemSetting{},
		&User{},
		&InviteCode{},
		&Node{},
		&UserNodePermission{},
		&Client{},
		&Tunnel{},
		&TrafficHourly{},
		&AuditLog{},
		&DNSProvider{},
		&Certificate{},
	); err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}

	s := &Store{DB: db}
	if hasLegacyHTTPSPort {
		_ = s.DB.Exec("UPDATE nodes SET vhost_https_port = vhost_http_s_port WHERE vhost_http_s_port > 0").Error
	}
	if hasLegacyAutoHTTPS {
		_ = s.DB.Exec("UPDATE nodes SET auto_https = auto_http_s").Error
	}
	if hasLegacyAutoHTTPS || renamedAutoHTTPS {
		_ = s.DB.Exec(`UPDATE nodes SET auto_https = 1,
			vhost_https_port = CASE WHEN vhost_https_port <= 0 THEN 443 ELSE vhost_https_port END
			WHERE EXISTS (SELECT 1 FROM certificates WHERE certificates.node_id = nodes.id AND certificates.status = ?)`, CertStatusValid).Error
	}
	if err := s.migrateDropTunnelClientFK(); err != nil {
		return nil, fmt.Errorf("migrate tunnels fk: %w", err)
	}
	if err := s.ensureDefaults(); err != nil {
		return nil, err
	}
	return s, nil
}

// renameLegacyNodeHTTPSColumns renames columns created by GORM's default naming strategy
// (AutoHTTPS -> auto_http_s, VhostHTTPSPort -> vhost_http_s_port) so AutoMigrate finds them
// under their explicit column tags. SQLite rejects adding a NOT NULL column without a default
// to a table that already contains rows, which used to crash-loop master on boot.
func renameLegacyNodeHTTPSColumns(db *gorm.DB) (renamedAutoHTTPS bool) {
	renames := [][2]string{
		{"vhost_http_s_port", "vhost_https_port"},
		{"auto_http_s", "auto_https"},
	}
	for _, r := range renames {
		from, to := r[0], r[1]
		if !tableHasColumn(db, "nodes", from) {
			continue
		}
		if tableHasColumn(db, "nodes", to) {
			// Partially migrated DB (a failed AutoMigrate already added the new column with its
			// default): copy legacy values once, then drop the old column so this never runs again
			// and cannot override later UI changes.
			copyLegacyNodeColumn(db, from, to)
			if err := db.Exec(`ALTER TABLE nodes DROP COLUMN "` + from + `"`).Error; err != nil {
				log.Printf("[store] drop legacy column nodes.%s failed: %v", from, err)
			}
			if from == "auto_http_s" {
				renamedAutoHTTPS = true
			}
			continue
		}
		if err := db.Exec(`ALTER TABLE nodes RENAME COLUMN "` + from + `" TO "` + to + `"`).Error; err != nil {
			log.Printf("[store] rename legacy column nodes.%s -> %s failed: %v", from, to, err)
			continue
		}
		if from == "auto_http_s" {
			renamedAutoHTTPS = true
		}
	}
	return renamedAutoHTTPS
}

func copyLegacyNodeColumn(db *gorm.DB, from, to string) {
	query := `UPDATE nodes SET "` + to + `" = "` + from + `" WHERE "` + to + `" = 0 AND "` + from + `" > 0`
	if from == "auto_http_s" {
		query = `UPDATE nodes SET "` + to + `" = "` + from + `" WHERE "` + to + `" = 0 AND "` + from + `" = 1`
	}
	if err := db.Exec(query).Error; err != nil {
		log.Printf("[store] copy legacy column nodes.%s -> %s failed: %v", from, to, err)
	}
}

func tableHasColumn(db *gorm.DB, table, col string) bool {
	type colRow struct {
		Name string `gorm:"column:name"`
	}
	var cols []colRow
	if err := db.Raw("PRAGMA table_info(" + table + ")").Scan(&cols).Error; err != nil {
		return false
	}
	for _, c := range cols {
		if strings.EqualFold(c.Name, col) {
			return true
		}
	}
	return false
}

// migrateDropTunnelClientFK upgrades legacy SQLite databases where `tunnels.client_id` had a
// FOREIGN KEY constraint referencing `clients(id)`, allowing account-scoped tunnels (client_id = 0).
func (s *Store) migrateDropTunnelClientFK() error {
	type fkRow struct {
		Table string `gorm:"column:table"`
	}
	var fks []fkRow
	if err := s.DB.Raw("PRAGMA foreign_key_list(tunnels)").Scan(&fks).Error; err != nil {
		return err
	}
	hasClientFK := false
	for _, fk := range fks {
		if strings.EqualFold(fk.Table, "clients") {
			hasClientFK = true
			break
		}
	}
	if !hasClientFK {
		return nil
	}

	if err := s.DB.Exec("PRAGMA foreign_keys=OFF;").Error; err != nil {
		return err
	}
	defer func() {
		_ = s.DB.Exec("PRAGMA foreign_keys=ON;").Error
	}()

	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("ALTER TABLE tunnels RENAME TO tunnels_legacy_fk").Error; err != nil {
			return err
		}
		var idxNames []string
		if err := tx.Raw("SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'tunnels_legacy_fk' AND sql IS NOT NULL").Scan(&idxNames).Error; err != nil {
			return err
		}
		for _, idx := range idxNames {
			if err := tx.Exec(`DROP INDEX IF EXISTS "` + strings.ReplaceAll(idx, `"`, `""`) + `"`).Error; err != nil {
				return err
			}
		}
		if err := tx.AutoMigrate(&Tunnel{}); err != nil {
			return err
		}
		type colInfo struct {
			Name string `gorm:"column:name"`
		}
		var oldCols, newCols []colInfo
		if err := tx.Raw("PRAGMA table_info(tunnels_legacy_fk)").Scan(&oldCols).Error; err != nil {
			return err
		}
		if err := tx.Raw("PRAGMA table_info(tunnels)").Scan(&newCols).Error; err != nil {
			return err
		}
		newSet := make(map[string]bool, len(newCols))
		for _, c := range newCols {
			newSet[c.Name] = true
		}
		var common []string
		for _, c := range oldCols {
			if newSet[c.Name] {
				common = append(common, `"`+c.Name+`"`)
			}
		}
		if len(common) > 0 {
			cols := strings.Join(common, ", ")
			copySQL := fmt.Sprintf("INSERT INTO tunnels (%s) SELECT %s FROM tunnels_legacy_fk", cols, cols)
			if err := tx.Exec(copySQL).Error; err != nil {
				return err
			}
		}
		return tx.Exec("DROP TABLE tunnels_legacy_fk").Error
	})
}

func (s *Store) ensureDefaults() error {
	var setting SystemSetting
	err := s.DB.First(&setting, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		jwtSec, err := crypto.RandomHex(32)
		if err != nil {
			return err
		}
		tokSec, err := crypto.RandomHex(32)
		if err != nil {
			return err
		}
		encKey, err := crypto.RandomHex(32)
		if err != nil {
			return err
		}
		setting = SystemSetting{
			ID:                    1,
			SiteName:              "MoFRP",
			RegistrationMode:      RegisterClosed,
			DefaultMaxTunnels:     10,
			DefaultMaxBandwidth:   20,
			DefaultTrafficQuotaGB: 100,
			ReservedSubdomains:    DefaultReservedSubdomains,
			JWTSecret:             jwtSec,
			TokenSecret:           tokSec,
			EncKey:                encKey,
			GitHubRepo:            "mohen-ink/MoFRP",
			GitHubMirror:          "https://ghfast.top/",
			UseGitHubMirror:       true,
		}
		if err := s.DB.Create(&setting).Error; err != nil {
			return err
		}
		return nil
	} else if err != nil {
		return err
	}

	dirty := false
	if setting.JWTSecret == "" {
		if v, err := crypto.RandomHex(32); err == nil {
			setting.JWTSecret = v
			dirty = true
		}
	}
	if setting.TokenSecret == "" {
		if v, err := crypto.RandomHex(32); err == nil {
			setting.TokenSecret = v
			dirty = true
		}
	}
	if setting.EncKey == "" {
		if v, err := crypto.RandomHex(32); err == nil {
			setting.EncKey = v
			dirty = true
		}
	}
	if setting.GitHubRepo == "" {
		setting.GitHubRepo = "mohen-ink/MoFRP"
		dirty = true
	}
	if setting.GitHubMirror == "" {
		setting.GitHubMirror = "https://ghfast.top/"
		dirty = true
	}
	if dirty {
		if err := s.DB.Save(&setting).Error; err != nil {
			return err
		}
	}
	return nil
}

// EnsureAdmin creates the initial super-admin if no users exist yet.
// Returns (created, plainPassword, error).
func (s *Store) EnsureAdmin(username, password string) (bool, string, error) {
	var count int64
	if err := s.DB.Model(&User{}).Count(&count).Error; err != nil {
		return false, "", err
	}
	if count > 0 {
		return false, "", nil
	}
	if username == "" {
		username = "admin"
	}
	generated := false
	if password == "" {
		rnd, err := crypto.RandomHex(8)
		if err != nil {
			return false, "", err
		}
		password = rnd
		generated = true
	}
	hash, err := crypto.HashPassword(password)
	if err != nil {
		return false, "", err
	}
	admin := User{
		Username:          username,
		PasswordHash:      hash,
		Role:              RoleAdmin,
		Status:            UserStatusActive,
		MaxTunnels:        0, // unlimited
		MaxBandwidthMbps:  0, // unlimited
		TrafficQuotaBytes: 0, // unlimited
	}
	if err := s.DB.Create(&admin).Error; err != nil {
		return false, "", err
	}
	if generated {
		return true, password, nil
	}
	return true, password, nil
}

// ResetRuntimeStatuses resets transient online states on Master boot.
func (s *Store) ResetRuntimeStatuses() {
	s.DB.Model(&Node{}).Where("status != ? OR update_status != ''", NodeStatusOffline).Updates(map[string]any{
		"status":         NodeStatusOffline,
		"active_conns":   0,
		"active_proxies": 0,
		"update_status":  "",
		"update_message": "",
	})
	s.DB.Model(&Client{}).Where("status != ?", ClientStatusOffline).Update("status", ClientStatusOffline)
	s.DB.Model(&Tunnel{}).Where("run_status != ?", TunnelRunStopped).Updates(map[string]any{
		"run_status": TunnelRunStopped,
		"cur_conns":  0,
	})
}

func (s *Store) AddAudit(actorID uint, actorName, action, target, detail, ip string) {
	_ = s.DB.Create(&AuditLog{
		ActorID:   actorID,
		ActorName: actorName,
		Action:    action,
		Target:    target,
		Detail:    detail,
		IP:        ip,
	}).Error
}

func (s *Store) GetSettings() (*SystemSetting, error) {
	var cfg SystemSetting
	if err := s.DB.First(&cfg, 1).Error; err != nil {
		return nil, err
	}
	return &cfg, nil
}

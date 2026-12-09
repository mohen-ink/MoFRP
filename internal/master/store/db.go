package store

import (
	"errors"
	"fmt"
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
	if err := s.ensureDefaults(); err != nil {
		return nil, err
	}
	return s, nil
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

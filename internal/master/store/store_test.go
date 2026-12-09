package store

import (
	"path/filepath"
	"testing"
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

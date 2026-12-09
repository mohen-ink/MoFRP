package client

import (
	"path/filepath"
	"testing"
)

func TestLoadOrCreateDeviceUIDPersistsAcrossLogoutAndRetries(t *testing.T) {
	sessPath := filepath.Join(t.TempDir(), "session.json")

	// First call generates and persists device_id even if session.json is never saved (e.g. login timeout)
	uid1 := LoadOrCreateDeviceUID(sessPath, "")
	if uid1 == "" {
		t.Fatal("expected non-empty device uid")
	}

	// Retry without session.json must reuse exact same device_id
	uid2 := LoadOrCreateDeviceUID(sessPath, "")
	if uid2 != uid1 {
		t.Fatalf("expected stable device uid on retry: %q != %q", uid2, uid1)
	}

	// Saving and clearing session.json (logout) must keep device_id intact
	if err := SaveSession(sessPath, &Session{
		MasterURL:          "http://127.0.0.1:7500",
		DeviceSessionToken: "tok",
		ClientID:           1,
		DeviceUID:          uid1,
	}); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	if err := ClearSession(sessPath); err != nil {
		t.Fatalf("ClearSession: %v", err)
	}

	uid3 := LoadOrCreateDeviceUID(sessPath, "")
	if uid3 != uid1 {
		t.Fatalf("expected stable device uid after logout: %q != %q", uid3, uid1)
	}
}

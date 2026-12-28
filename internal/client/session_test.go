package client

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func makeTestJWT(exp time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]any{"exp": exp.Unix()})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func TestJWTNeedsRefresh(t *testing.T) {
	if !JWTNeedsRefresh("", time.Hour) {
		t.Fatal("empty jwt should need refresh")
	}
	if !JWTNeedsRefresh("not-a-jwt", time.Hour) {
		t.Fatal("malformed jwt should need refresh")
	}
	if !JWTNeedsRefresh(makeTestJWT(time.Now().Add(-time.Minute)), time.Hour) {
		t.Fatal("expired jwt should need refresh")
	}
	if !JWTNeedsRefresh(makeTestJWT(time.Now().Add(30*time.Minute)), time.Hour) {
		t.Fatal("jwt expiring within window should need refresh")
	}
	if JWTNeedsRefresh(makeTestJWT(time.Now().Add(48*time.Hour)), 24*time.Hour) {
		t.Fatal("fresh jwt beyond window should not need refresh")
	}
}

func TestRefreshClientJWTErrors(t *testing.T) {
	oldMaster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer oldMaster.Close()

	if _, err := RefreshClientJWT(oldMaster.URL, "dev-tok"); !errors.Is(err, ErrRefreshUnsupported) {
		t.Fatalf("expected ErrRefreshUnsupported for 404, got: %v", err)
	}

	revokedMaster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid or revoked client session"}`))
	}))
	defer revokedMaster.Close()

	if _, err := RefreshClientJWT(revokedMaster.URL, "dev-tok"); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("expected ErrSessionRevoked for 401, got: %v", err)
	}
}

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

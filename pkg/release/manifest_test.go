package release

import (
	"testing"
)

func TestParseManifest(t *testing.T) {
	raw := []byte(`{"version":"v0.2.0","previous":"v0.1.6","components":{"master":true,"node":false,"client":false,"desktop":false}}`)
	m, err := ParseManifest(raw)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.Version != "v0.2.0" || m.Previous != "v0.1.6" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	cases := map[string]bool{
		"master":  true,
		"node":    false,
		"client":  false,
		"desktop": false,
		"unknown": true, // unknown components must never suppress updates
	}
	for name, want := range cases {
		if got := m.Changed(name); got != want {
			t.Errorf("Changed(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestManifestNilDefaultsToChanged(t *testing.T) {
	var m *Manifest
	for _, name := range []string{"master", "node", "client", "desktop"} {
		if !m.Changed(name) {
			t.Errorf("nil manifest should report %q as changed", name)
		}
	}
}

func TestParseManifestRejectsGarbage(t *testing.T) {
	if _, err := ParseManifest([]byte("not json")); err == nil {
		t.Fatal("expected malformed manifest to fail")
	}
}

package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		cur, latest string
		want        bool
	}{
		{"v0.1.2", "v0.1.3", true},
		{"v0.1.2", "v0.2.0", true},
		{"v0.1.2", "v1.0.0", true},
		{"v0.1.2", "v0.1.2", false},
		{"v0.1.3", "v0.1.2", false},
		{"0.1.2", "v0.1.3", true},
		{"v0.1.2", "", false},
	}
	for _, tc := range cases {
		if got := IsNewerVersion(tc.cur, tc.latest); got != tc.want {
			t.Errorf("IsNewerVersion(%q, %q) = %v, want %v", tc.cur, tc.latest, got, tc.want)
		}
	}
}

func TestUpdateConfigSaveAndProxyValidation(t *testing.T) {
	sessionPath := filepath.Join(t.TempDir(), "session.json")

	def := LoadUpdateConfig(sessionPath)
	if !def.UseGitHubMirror || def.GitHubRepo != DefaultUpdateGitHubRepo {
		t.Fatalf("unexpected default config: %+v", def)
	}

	if _, err := SaveUpdateConfig(sessionPath, UpdateConfig{ProxyURL: "ftp://127.0.0.1:21"}); err == nil {
		t.Fatal("expected ftp proxy URL to be rejected")
	}

	saved, err := SaveUpdateConfig(sessionPath, UpdateConfig{
		GitHubRepo:      "mohen-ink/MoFRP",
		UseGitHubMirror: false,
		GitHubMirror:    "https://mirror.example.com",
		ProxyURL:        "socks5://127.0.0.1:7897",
	})
	if err != nil {
		t.Fatalf("SaveUpdateConfig failed: %v", err)
	}
	if saved.GitHubMirror != "https://mirror.example.com/" {
		t.Fatalf("expected trailing slash on mirror, got %q", saved.GitHubMirror)
	}

	reloaded := LoadUpdateConfig(sessionPath)
	if reloaded.UseGitHubMirror != false || reloaded.ProxyURL != "socks5://127.0.0.1:7897" {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}
}

func TestCheckAndDownloadVerifiedClientAsset(t *testing.T) {
	assetName := TargetClientAssetName("cli", runtime.GOOS, runtime.GOARCH)
	payload := []byte("fake-mofrp-client-binary-v9.9.9")
	sumBytes := sha256.Sum256(payload)
	sumHex := hex.EncodeToString(sumBytes[:])

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/mohen-ink/MoFRP/releases/latest" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v9.9.9",
				"body":         "### Changes\n- test release",
				"published_at": "2026-12-09T00:00:00Z",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer apiSrv.Close()

	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mohen-ink/MoFRP/releases/download/v9.9.9/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%s  %s\n", sumHex, assetName)
		case "/mohen-ink/MoFRP/releases/download/v9.9.9/" + assetName:
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer webSrv.Close()

	oldAPI, oldWeb := githubAPIBaseURL, githubWebBaseURL
	githubAPIBaseURL = apiSrv.URL
	githubWebBaseURL = webSrv.URL
	defer func() {
		githubAPIBaseURL = oldAPI
		githubWebBaseURL = oldWeb
	}()

	sessionPath := filepath.Join(t.TempDir(), "session.json")
	useMirror := false
	chk, err := CheckGitHubUpdate(context.Background(), sessionPath, UpdateOptions{
		UseGitHubMirror: &useMirror,
		Mode:            "cli",
	})
	if err != nil {
		t.Fatalf("CheckGitHubUpdate: %v", err)
	}
	if chk.LatestVersion != "v9.9.9" || !chk.HasUpdate || chk.AssetName != assetName {
		t.Fatalf("unexpected check result: %+v", chk)
	}

	stageDir := filepath.Join(t.TempDir(), "stage")
	res, err := DownloadVerifiedClientAsset(context.Background(), sessionPath, UpdateOptions{
		UseGitHubMirror: &useMirror,
		Mode:            "cli",
	}, stageDir, nil)
	if err != nil {
		t.Fatalf("DownloadVerifiedClientAsset: %v", err)
	}
	if res.Version != "v9.9.9" || res.SHA256 != sumHex {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	gotBytes, err := os.ReadFile(res.InstallerPath)
	if err != nil || string(gotBytes) != string(payload) {
		t.Fatalf("downloaded file mismatch: err=%v content=%q", err, string(gotBytes))
	}
}

func TestCheckUpdateHonorsReleaseManifest(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/mohen-ink/MoFRP/releases/latest" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v9.9.9",
				"body":         "notes",
				"published_at": "2026-12-09T00:00:00Z",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer apiSrv.Close()

	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mohen-ink/MoFRP/releases/download/v9.9.9/components.json" {
			_, _ = w.Write([]byte(`{"version":"v9.9.9","components":{"master":true,"node":true,"client":true,"desktop":false}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer webSrv.Close()

	oldAPI, oldWeb := githubAPIBaseURL, githubWebBaseURL
	githubAPIBaseURL = apiSrv.URL
	githubWebBaseURL = webSrv.URL
	defer func() {
		githubAPIBaseURL = oldAPI
		githubWebBaseURL = oldWeb
	}()

	sessionPath := filepath.Join(t.TempDir(), "session.json")
	useMirror := false

	desktop, err := CheckGitHubUpdate(context.Background(), sessionPath, UpdateOptions{
		UseGitHubMirror: &useMirror,
		Mode:            "desktop",
	})
	if err != nil {
		t.Fatalf("desktop check: %v", err)
	}
	if desktop.Component != "desktop" || desktop.ComponentChanged || desktop.HasUpdate {
		t.Fatalf("desktop must not be prompted when components.desktop=false: %+v", desktop)
	}

	cli, err := CheckGitHubUpdate(context.Background(), sessionPath, UpdateOptions{
		UseGitHubMirror: &useMirror,
		Mode:            "cli",
	})
	if err != nil {
		t.Fatalf("cli check: %v", err)
	}
	if cli.Component != "client" || !cli.ComponentChanged || !cli.HasUpdate {
		t.Fatalf("cli must still update when components.client=true: %+v", cli)
	}
}

func TestCheckUpdateWithoutManifestFallsBackToVersion(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/mohen-ink/MoFRP/releases/latest" {
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v9.9.9"})
			return
		}
		http.NotFound(w, r)
	}))
	defer apiSrv.Close()

	webSrv := httptest.NewServer(http.NotFoundHandler())
	defer webSrv.Close()

	oldAPI, oldWeb := githubAPIBaseURL, githubWebBaseURL
	githubAPIBaseURL = apiSrv.URL
	githubWebBaseURL = webSrv.URL
	defer func() {
		githubAPIBaseURL = oldAPI
		githubWebBaseURL = oldWeb
	}()

	sessionPath := filepath.Join(t.TempDir(), "session.json")
	useMirror := false
	chk, err := CheckGitHubUpdate(context.Background(), sessionPath, UpdateOptions{
		UseGitHubMirror: &useMirror,
		Mode:            "desktop",
	})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !chk.ComponentChanged || !chk.HasUpdate {
		t.Fatalf("missing manifest must keep version-only update behaviour: %+v", chk)
	}
}

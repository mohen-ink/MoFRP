package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"mofrp/internal/master/store"
	"mofrp/pkg/crypto"
	"mofrp/pkg/protocol"
	"mofrp/pkg/release"
	"mofrp/pkg/version"
)

// StandardReleaseAssets lists all published binary/installer filenames for each MoFRP release.
var StandardReleaseAssets = []string{
	"mofrp-master-linux-amd64",
	"mofrp-master-linux-arm64",
	"mofrp-node-linux-amd64",
	"mofrp-node-linux-arm64",
	"mofrp-client-linux-amd64",
	"mofrp-client-linux-arm64",
	"mofrp-client-windows-amd64.exe",
	"MoFRP-Setup-windows-amd64.exe",
}

type UpdateCheckResult struct {
	CurrentVersion   string             `json:"current_version"`
	LatestVersion    string             `json:"latest_version"`
	SyncedVersion    string             `json:"synced_version"`
	HasUpdate        bool               `json:"has_update"`
	ComponentChanged bool               `json:"component_changed"`
	Components       release.Components `json:"components"`
	ReleaseURL       string             `json:"release_url"`
	ReleaseNotes     string             `json:"release_notes"`
	PublishedAt      string             `json:"published_at"`
	Assets           []string           `json:"assets"`
	UseGitHubMirror  bool               `json:"use_github_mirror"`
	GitHubMirror     string             `json:"github_mirror"`
	GitHubRepo       string             `json:"github_repo"`
	UpdateProxyURL   string             `json:"update_proxy_url"`
}

type DownloadItem struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SyncResult struct {
	Version    string   `json:"version"`
	Synced     []string `json:"synced"`
	Skipped    []string `json:"skipped,omitempty"`
	Restarting bool     `json:"restarting,omitempty"`
}

// ValidateProxyURL validates an optional HTTP/HTTPS/SOCKS5 proxy URL for Master updates.
func ValidateProxyURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid update proxy url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("update proxy url must use http://, https://, socks5://, or socks5h://")
	}
	if strings.TrimSpace(u.Host) == "" || strings.TrimSpace(u.Hostname()) == "" {
		return nil, fmt.Errorf("update proxy url must include a host")
	}
	return u, nil
}

func newUpdateHTTPClient(timeout time.Duration, proxyRaw string, noRedirect bool) (*http.Client, error) {
	parsedProxy, err := ValidateProxyURL(proxyRaw)
	if err != nil {
		return nil, err
	}
	var tr *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = dt.Clone()
	} else {
		tr = &http.Transport{}
	}
	if parsedProxy != nil {
		tr.Proxy = http.ProxyURL(parsedProxy)
	}
	c := &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
	if noRedirect {
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return c, nil
}

func (s *MasterService) resolveUpdateOptions(useMirror *bool, mirrorURL string, proxyURL *string) (repo string, use bool, mirror string, proxy string) {
	cfg, err := s.Store.GetSettings()
	repo = "mohen-ink/MoFRP"
	use = true
	mirror = "https://ghfast.top/"
	proxy = ""
	if err == nil {
		if strings.TrimSpace(cfg.GitHubRepo) != "" {
			repo = strings.TrimSpace(cfg.GitHubRepo)
		}
		use = cfg.UseGitHubMirror
		if strings.TrimSpace(cfg.GitHubMirror) != "" {
			mirror = strings.TrimSpace(cfg.GitHubMirror)
		}
		proxy = strings.TrimSpace(cfg.UpdateProxyURL)
	}
	if useMirror != nil {
		use = *useMirror
	}
	if strings.TrimSpace(mirrorURL) != "" {
		mirror = strings.TrimSpace(mirrorURL)
	}
	if proxyURL != nil {
		proxy = strings.TrimSpace(*proxyURL)
	}
	if !strings.HasSuffix(mirror, "/") {
		mirror += "/"
	}
	return repo, use, mirror, proxy
}

func applyGitHubMirror(rawURL string, useMirror bool, mirrorBase string) string {
	if !useMirror || mirrorBase == "" {
		return rawURL
	}
	if strings.HasPrefix(rawURL, "https://github.com/") || strings.HasPrefix(rawURL, "https://raw.githubusercontent.com/") {
		return strings.TrimRight(mirrorBase, "/") + "/" + rawURL
	}
	return rawURL
}

func (s *MasterService) CheckLatestRelease(useMirror *bool, mirrorURL string, proxyURL *string) (*UpdateCheckResult, error) {
	repo, use, mirror, proxy := s.resolveUpdateOptions(useMirror, mirrorURL, proxyURL)
	cfg, _ := s.Store.GetSettings()
	synced := ""
	if cfg != nil {
		synced = cfg.SyncedVersion
	}

	client, err := newUpdateHTTPClient(20*time.Second, proxy, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, _ := http.NewRequest(http.MethodGet, apiURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MoFRP-Master/"+version.Version)

	var latestTag, releaseNotes, publishedAt string
	var assets []string

	resp, err := client.Do(req)
	if err == nil && resp.StatusCode == http.StatusOK {
		defer resp.Body.Close()
		var gh struct {
			TagName     string `json:"tag_name"`
			Body        string `json:"body"`
			PublishedAt string `json:"published_at"`
			Assets      []struct {
				Name string `json:"name"`
			} `json:"assets"`
		}
		if decErr := json.NewDecoder(resp.Body).Decode(&gh); decErr == nil && gh.TagName != "" {
			latestTag = gh.TagName
			releaseNotes = gh.Body
			publishedAt = gh.PublishedAt
			for _, a := range gh.Assets {
				assets = append(assets, a.Name)
			}
		}
	} else {
		if resp != nil {
			_ = resp.Body.Close()
		}
		// Fallback via redirect on releases/latest (works even through mirror when api.github.com is blocked)
		tag, fbErr := discoverLatestTagViaRedirect(repo, use, mirror, proxy)
		if fbErr != nil {
			if err != nil {
				return nil, fmt.Errorf("failed to query github release: %v (fallback: %v)", err, fbErr)
			}
			return nil, fmt.Errorf("failed to query github release: %v", fbErr)
		}
		latestTag = tag
		assets = append([]string{}, StandardReleaseAssets...)
		assets = append(assets, "SHA256SUMS")
	}

	// A release that only changed the node or client must not ask the Master
	// operator to redeploy the Master. Missing manifests keep the old
	// version-only behaviour.
	components := release.Components{}
	componentChanged := true
	if m, mErr := fetchReleaseManifest(repo, latestTag, use, mirror, proxy); mErr == nil {
		components = m.Components
		componentChanged = m.Changed("master")
	}

	return &UpdateCheckResult{
		CurrentVersion:   version.Version,
		LatestVersion:    latestTag,
		SyncedVersion:    synced,
		HasUpdate:        latestTag != "" && latestTag != version.Version && componentChanged,
		ComponentChanged: componentChanged,
		Components:       components,
		ReleaseURL:       fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, latestTag),
		ReleaseNotes:     releaseNotes,
		PublishedAt:      publishedAt,
		Assets:           assets,
		UseGitHubMirror:  use,
		GitHubMirror:     mirror,
		GitHubRepo:       repo,
		UpdateProxyURL:   proxy,
	}, nil
}

// fetchReleaseManifest loads components.json from a GitHub release. Releases
// published before manifests existed return an error; callers then fall back
// to plain version comparison.
func fetchReleaseManifest(repo, tag string, useMirror bool, mirror, proxy string) (*release.Manifest, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return nil, errors.New("empty release tag")
	}
	raw := fmt.Sprintf("https://github.com/%s/releases/download/%s/components.json", repo, tag)
	b, err := httpDownloadBytes(applyGitHubMirror(raw, useMirror, mirror), proxy, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return release.ParseManifest(b)
}

func discoverLatestTagViaRedirect(repo string, useMirror bool, mirrorBase, proxyURL string) (string, error) {
	target := applyGitHubMirror(fmt.Sprintf("https://github.com/%s/releases/latest", repo), useMirror, mirrorBase)
	noRedirectClient, err := newUpdateHTTPClient(20*time.Second, proxyURL, true)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("User-Agent", "MoFRP-Master/"+version.Version)
	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	loc := resp.Header.Get("Location")
	if idx := strings.LastIndex(loc, "/tag/"); idx >= 0 {
		tag := strings.TrimSpace(loc[idx+5:])
		if q := strings.IndexAny(tag, "?#"); q >= 0 {
			tag = tag[:q]
		}
		if tag != "" {
			return tag, nil
		}
	}
	return "", fmt.Errorf("could not determine latest tag (HTTP %d)", resp.StatusCode)
}

// SyncReleaseBinaries downloads SHA256SUMS and all release binaries into DownloadsDir and verifies SHA-256.
func (s *MasterService) SyncReleaseBinaries(tag string, useMirror *bool, mirrorURL string, proxyURL *string) (*SyncResult, error) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	return s.syncReleaseBinariesLocked(tag, useMirror, mirrorURL, proxyURL)
}

func (s *MasterService) syncReleaseBinariesLocked(tag string, useMirror *bool, mirrorURL string, proxyURL *string) (*SyncResult, error) {
	repo, use, mirror, proxy := s.resolveUpdateOptions(useMirror, mirrorURL, proxyURL)
	if _, err := ValidateProxyURL(proxy); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	if strings.TrimSpace(tag) == "" {
		chk, err := s.CheckLatestRelease(useMirror, mirrorURL, proxyURL)
		if err != nil {
			return nil, err
		}
		tag = chk.LatestVersion
	}
	if tag == "" {
		return nil, fmt.Errorf("%w: target release tag is empty", ErrBadRequest)
	}
	if err := os.MkdirAll(s.DownloadsDir, 0o755); err != nil {
		return nil, err
	}

	// Best-effort: tell node/client UIs which artifacts this release really changed.
	manifest, _ := fetchReleaseManifest(repo, tag, use, mirror, proxy)

	baseRaw := fmt.Sprintf("https://github.com/%s/releases/download/%s/", repo, tag)
	sumsURL := applyGitHubMirror(baseRaw+"SHA256SUMS", use, mirror)
	sumsBytes, err := httpDownloadBytes(sumsURL, proxy, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("download SHA256SUMS failed: %w", err)
	}
	sums := crypto.ParseSHA256Sums(string(sumsBytes))
	if len(sums) == 0 {
		return nil, errors.New("SHA256SUMS is empty or malformed")
	}

	res := &SyncResult{Version: tag}
	// Preserve deterministic order
	names := make([]string, 0, len(sums))
	for name := range sums {
		if !isSafeDownloadName(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		expected := sums[name]
		dst := filepath.Join(s.DownloadsDir, name)
		// Skip download if file already exists with matching SHA256
		if err := crypto.VerifySHA256(dst, expected); err == nil {
			res.Synced = append(res.Synced, name)
			continue
		}
		assetURL := applyGitHubMirror(baseRaw+name, use, mirror)
		tmp := dst + ".tmp"
		if err := httpDownloadFile(assetURL, tmp, proxy, 10*time.Minute); err != nil {
			_ = os.Remove(tmp)
			log.Printf("[master] sync asset %s failed: %v", name, err)
			res.Skipped = append(res.Skipped, name)
			continue
		}
		if err := crypto.VerifySHA256(tmp, expected); err != nil {
			_ = os.Remove(tmp)
			log.Printf("[master] sha256 verify %s failed: %v", name, err)
			res.Skipped = append(res.Skipped, name)
			continue
		}
		if !strings.HasSuffix(name, ".exe") {
			_ = os.Chmod(tmp, 0o755)
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			return nil, fmt.Errorf("install asset %s: %w", name, err)
		}
		res.Synced = append(res.Synced, name)
	}

	// Write SHA256SUMS atomically
	sumsTmp := filepath.Join(s.DownloadsDir, "SHA256SUMS.tmp")
	if err := os.WriteFile(sumsTmp, sumsBytes, 0o644); err == nil {
		_ = os.Rename(sumsTmp, filepath.Join(s.DownloadsDir, "SHA256SUMS"))
	}

	// Persist synced version, component flags, mirror & proxy preference.
	if cfg, err := s.Store.GetSettings(); err == nil {
		cfg.SyncedVersion = tag
		if manifest != nil {
			if b, mErr := json.Marshal(manifest.Components); mErr == nil {
				cfg.SyncedComponents = string(b)
			}
		} else {
			// Unknown metadata must not suppress node update prompts.
			cfg.SyncedComponents = ""
		}
		cfg.UseGitHubMirror = use
		cfg.GitHubMirror = mirror
		cfg.UpdateProxyURL = proxy
		_ = s.Store.DB.Save(cfg).Error
	}
	return res, nil
}

// SelfUpdateMaster syncs all release binaries into DownloadsDir, replaces the running master binary atomically,
// and triggers graceful shutdown after 1.5s so systemd restarts the new version.
func (s *MasterService) SelfUpdateMaster(actorID uint, actorName, tag string, useMirror *bool, mirrorURL string, proxyURL *string, ip string) (*SyncResult, error) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	res, err := s.syncReleaseBinariesLocked(tag, useMirror, mirrorURL, proxyURL)
	if err != nil {
		return nil, err
	}

	assetName := fmt.Sprintf("mofrp-master-%s-%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		assetName += ".exe"
	}
	srcPath := filepath.Join(s.DownloadsDir, assetName)
	if _, err := os.Stat(srcPath); err != nil {
		return nil, fmt.Errorf("downloaded release does not contain %s", assetName)
	}

	sumsBytes, err := os.ReadFile(filepath.Join(s.DownloadsDir, "SHA256SUMS"))
	if err != nil {
		return nil, fmt.Errorf("read SHA256SUMS: %w", err)
	}
	sums := crypto.ParseSHA256Sums(string(sumsBytes))
	expected := sums[assetName]
	if err := crypto.VerifySHA256(srcPath, expected); err != nil {
		return nil, fmt.Errorf("verify master binary sha256: %w", err)
	}

	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	tmpTarget := exePath + ".new"
	if err := copyFile(srcPath, tmpTarget, 0o755); err != nil {
		return nil, fmt.Errorf("stage new master binary: %w", err)
	}
	if err := crypto.VerifySHA256(tmpTarget, expected); err != nil {
		_ = os.Remove(tmpTarget)
		return nil, err
	}
	if err := os.Rename(tmpTarget, exePath); err != nil {
		_ = os.Remove(tmpTarget)
		return nil, fmt.Errorf("replace master binary failed (check file permissions): %w", err)
	}

	res.Restarting = true
	s.Store.AddAudit(actorID, actorName, "system.self_update", res.Version, fmt.Sprintf("synced=%d assets, restarting", len(res.Synced)), ip)

	if s.selfRestartFn != nil {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			log.Printf("[master] exiting for systemd restart into %s", res.Version)
			s.selfRestartFn()
		}()
	}
	return res, nil
}

// TriggerNodeOTAUpdate commands an online node to download and apply its matching binary from Master /downloads/ (with GitHub fallback).
func (s *MasterService) TriggerNodeOTAUpdate(actorID uint, actorName string, nodeID uint, masterBaseURL, ip string) (*protocol.NodeSelfUpdatePayload, error) {
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, ErrNotFound
	}
	if !s.Hub.IsNodeOnline(node.ID) {
		return nil, fmt.Errorf("%w: node %q is offline", ErrBadRequest, node.Name)
	}

	osArch := strings.TrimSpace(node.OSArch)
	if osArch == "" {
		osArch = "linux/amd64"
	}
	parts := strings.Split(osArch, "/")
	goos, goarch := "linux", "amd64"
	if len(parts) == 2 {
		goos, goarch = parts[0], parts[1]
	}
	assetName := fmt.Sprintf("mofrp-node-%s-%s", goos, goarch)
	if goos == "windows" {
		assetName += ".exe"
	}

	// Ensure binary exists in DownloadsDir; auto-sync latest release if missing
	assetPath := filepath.Join(s.DownloadsDir, assetName)
	sumsPath := filepath.Join(s.DownloadsDir, "SHA256SUMS")
	if _, err := os.Stat(assetPath); err != nil {
		if _, syncErr := s.SyncReleaseBinaries("", nil, "", nil); syncErr != nil {
			return nil, fmt.Errorf("local downloads cache missing %s and auto-sync failed: %w", assetName, syncErr)
		}
	}

	sumsBytes, err := os.ReadFile(sumsPath)
	if err != nil {
		return nil, fmt.Errorf("missing SHA256SUMS in downloads directory: %w", err)
	}
	sums := crypto.ParseSHA256Sums(string(sumsBytes))
	expectedSHA := sums[assetName]
	if expectedSHA == "" {
		expectedSHA, err = crypto.FileSHA256(assetPath)
		if err != nil {
			return nil, fmt.Errorf("asset %s not found in downloads directory", assetName)
		}
	}

	cfg, _ := s.Store.GetSettings()
	targetVer := version.Version
	repo, useMirror, mirror, _ := s.resolveUpdateOptions(nil, "", nil)
	if cfg != nil {
		if cfg.SyncedVersion != "" {
			targetVer = cfg.SyncedVersion
		}
		if strings.TrimSpace(cfg.DownloadBaseURL) != "" {
			masterBaseURL = strings.TrimSpace(cfg.DownloadBaseURL)
		}
	}
	masterBaseURL = strings.TrimRight(masterBaseURL, "/")
	downloadURL := masterBaseURL + "/downloads/" + assetName
	fallbackRaw := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, targetVer, assetName)
	fallbackURL := applyGitHubMirror(fallbackRaw, useMirror, mirror)

	payload := protocol.NodeSelfUpdatePayload{
		Version:     targetVer,
		DownloadURL: downloadURL,
		FallbackURL: fallbackURL,
		SHA256:      expectedSHA,
	}

	_ = s.Store.DB.Model(&node).Updates(map[string]any{
		"update_status":  "queued",
		"update_message": "已下发更新指令 (" + targetVer + ")",
	}).Error

	if err := s.Hub.SendToNode(node.ID, protocol.TypeNodeSelfUpdate, payload); err != nil {
		return nil, err
	}
	s.Store.AddAudit(actorID, actorName, "node.ota_update", node.Name, fmt.Sprintf("target=%s asset=%s", targetVer, assetName), ip)
	return &payload, nil
}

func (s *MasterService) ListDownloads() ([]DownloadItem, string, error) {
	cfg, _ := s.Store.GetSettings()
	syncedVer := ""
	if cfg != nil {
		syncedVer = cfg.SyncedVersion
	}
	entries, err := os.ReadDir(s.DownloadsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []DownloadItem{}, syncedVer, nil
		}
		return nil, syncedVer, err
	}
	sums := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(s.DownloadsDir, "SHA256SUMS")); err == nil {
		sums = crypto.ParseSHA256Sums(string(b))
	}
	items := make([]DownloadItem, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, DownloadItem{
			Name:      e.Name(),
			Size:      info.Size(),
			SHA256:    sums[e.Name()],
			UpdatedAt: info.ModTime(),
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, syncedVer, nil
}

func isSafeDownloadName(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	return true
}

func httpDownloadBytes(rawURL, proxyURL string, timeout time.Duration) ([]byte, error) {
	c, err := newUpdateHTTPClient(timeout, proxyURL, false)
	if err != nil {
		return nil, err
	}
	req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
	req.Header.Set("User-Agent", "MoFRP-Master/"+version.Version)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
}

func httpDownloadFile(rawURL, dst, proxyURL string, timeout time.Duration) error {
	c, err := newUpdateHTTPClient(timeout, proxyURL, false)
	if err != nil {
		return err
	}
	req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
	req.Header.Set("User-Agent", "MoFRP-Master/"+version.Version)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

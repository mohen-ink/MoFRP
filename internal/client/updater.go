package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"mofrp/pkg/crypto"
	"mofrp/pkg/release"
)

const (
	DefaultUpdateGitHubRepo   = "mohen-ink/MoFRP"
	DefaultUpdateGitHubMirror = "https://ghfast.top/"
)

// Overridable in tests.
var (
	githubAPIBaseURL = "https://api.github.com"
	githubWebBaseURL = "https://github.com"
)

// UpdateConfig persists client-side GitHub update preferences next to session.json.
type UpdateConfig struct {
	GitHubRepo      string `json:"github_repo"`
	UseGitHubMirror bool   `json:"use_github_mirror"`
	GitHubMirror    string `json:"github_mirror"`
	ProxyURL        string `json:"proxy_url"`
}

// UpdateOptions allows overriding persisted UpdateConfig on a single check/apply call.
type UpdateOptions struct {
	Tag             string  `json:"tag,omitempty"`
	GitHubRepo      string  `json:"github_repo,omitempty"`
	UseGitHubMirror *bool   `json:"use_github_mirror,omitempty"`
	GitHubMirror    string  `json:"github_mirror,omitempty"`
	ProxyURL        *string `json:"proxy_url,omitempty"`
	Mode            string  `json:"mode,omitempty"` // "desktop" or "cli"
}

type UpdateCheckResult struct {
	CurrentVersion   string `json:"current_version"`
	LatestVersion    string `json:"latest_version"`
	HasUpdate        bool   `json:"has_update"`
	Component        string `json:"component"`
	ComponentChanged bool   `json:"component_changed"`
	ReleaseURL       string `json:"release_url"`
	ReleaseNotes     string `json:"release_notes"`
	PublishedAt      string `json:"published_at"`
	AssetName        string `json:"asset_name"`
	GitHubRepo       string `json:"github_repo"`
	UseGitHubMirror  bool   `json:"use_github_mirror"`
	GitHubMirror     string `json:"github_mirror"`
	ProxyURL         string `json:"proxy_url"`
}

type UpdateProgress struct {
	Active          bool   `json:"active"`
	Stage           string `json:"stage"` // idle, checking, downloading, verifying, ready, replaced, error
	Version         string `json:"version,omitempty"`
	AssetName       string `json:"asset_name,omitempty"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes"`
	Message         string `json:"message,omitempty"`
	Error           string `json:"error,omitempty"`
	InstallerPath   string `json:"installer_path,omitempty"`
}

type UpdateApplyResult struct {
	Version       string `json:"version"`
	AssetName     string `json:"asset_name"`
	SHA256        string `json:"sha256"`
	Mode          string `json:"mode"`
	InstallerPath string `json:"installer_path,omitempty"`
	ReplacedPath  string `json:"replaced_path,omitempty"`
}

func DefaultUpdateConfig() UpdateConfig {
	return UpdateConfig{
		GitHubRepo:      DefaultUpdateGitHubRepo,
		UseGitHubMirror: true,
		GitHubMirror:    DefaultUpdateGitHubMirror,
		ProxyURL:        "",
	}
}

func updateConfigPath(sessionPath string) string {
	if strings.TrimSpace(sessionPath) == "" {
		sessionPath = DefaultSessionPath()
	}
	return filepath.Join(filepath.Dir(sessionPath), "update_config.json")
}

func LoadUpdateConfig(sessionPath string) UpdateConfig {
	cfg := DefaultUpdateConfig()
	b, err := os.ReadFile(updateConfigPath(sessionPath))
	if err != nil {
		return cfg
	}
	var disk UpdateConfig
	if err := json.Unmarshal(b, &disk); err != nil {
		return cfg
	}
	if strings.TrimSpace(disk.GitHubRepo) != "" {
		cfg.GitHubRepo = strings.TrimSpace(disk.GitHubRepo)
	}
	cfg.UseGitHubMirror = disk.UseGitHubMirror
	if strings.TrimSpace(disk.GitHubMirror) != "" {
		cfg.GitHubMirror = normalizeMirrorURL(disk.GitHubMirror)
	}
	cfg.ProxyURL = strings.TrimSpace(disk.ProxyURL)
	return cfg
}

func SaveUpdateConfig(sessionPath string, cfg UpdateConfig) (UpdateConfig, error) {
	if _, err := ValidateUpdateProxyURL(cfg.ProxyURL); err != nil {
		return cfg, err
	}
	if strings.TrimSpace(cfg.GitHubRepo) == "" {
		cfg.GitHubRepo = DefaultUpdateGitHubRepo
	} else {
		cfg.GitHubRepo = strings.TrimSpace(cfg.GitHubRepo)
	}
	if strings.TrimSpace(cfg.GitHubMirror) == "" {
		cfg.GitHubMirror = DefaultUpdateGitHubMirror
	} else {
		cfg.GitHubMirror = normalizeMirrorURL(cfg.GitHubMirror)
	}
	cfg.ProxyURL = strings.TrimSpace(cfg.ProxyURL)

	p := updateConfigPath(sessionPath)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return cfg, err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return cfg, err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return cfg, err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return cfg, err
	}
	return cfg, nil
}

func ValidateUpdateProxyURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid update proxy url: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("update proxy url must use http://, https://, socks5://, or socks5h://")
	}
	if strings.TrimSpace(u.Host) == "" || strings.TrimSpace(u.Hostname()) == "" {
		return nil, fmt.Errorf("update proxy url must include a host")
	}
	return u, nil
}

func normalizeMirrorURL(mirror string) string {
	mirror = strings.TrimSpace(mirror)
	if mirror == "" {
		return DefaultUpdateGitHubMirror
	}
	if !strings.HasSuffix(mirror, "/") {
		mirror += "/"
	}
	return mirror
}

func applyClientGitHubMirror(rawURL string, useMirror bool, mirrorBase string) string {
	if !useMirror || strings.TrimSpace(mirrorBase) == "" {
		return rawURL
	}
	if strings.HasPrefix(rawURL, "https://github.com/") || strings.HasPrefix(rawURL, "https://raw.githubusercontent.com/") {
		return strings.TrimRight(mirrorBase, "/") + "/" + rawURL
	}
	return rawURL
}

func newClientUpdateHTTPClient(timeout time.Duration, proxyRaw string, noRedirect bool) (*http.Client, error) {
	parsedProxy, err := ValidateUpdateProxyURL(proxyRaw)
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

func mergeUpdateConfig(base UpdateConfig, opts UpdateOptions) UpdateConfig {
	cfg := base
	if strings.TrimSpace(opts.GitHubRepo) != "" {
		cfg.GitHubRepo = strings.TrimSpace(opts.GitHubRepo)
	}
	if opts.UseGitHubMirror != nil {
		cfg.UseGitHubMirror = *opts.UseGitHubMirror
	}
	if strings.TrimSpace(opts.GitHubMirror) != "" {
		cfg.GitHubMirror = normalizeMirrorURL(opts.GitHubMirror)
	}
	if opts.ProxyURL != nil {
		cfg.ProxyURL = strings.TrimSpace(*opts.ProxyURL)
	}
	cfg.GitHubMirror = normalizeMirrorURL(cfg.GitHubMirror)
	return cfg
}

// TargetClientAssetName resolves the release asset filename for the requested update mode and platform.
func TargetClientAssetName(mode, goos, goarch string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "desktop") && goos == "windows" {
		return "MoFRP-Setup-windows-amd64.exe"
	}
	name := fmt.Sprintf("mofrp-client-%s-%s", goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// IsNewerVersion returns true when latest is strictly newer than current (or differs if non-semver).
func IsNewerVersion(current, latest string) bool {
	c := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(current), "v"), "V")
	l := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(latest), "v"), "V")
	if l == "" || l == c {
		return false
	}
	cParts, cOK := parseSemverParts(c)
	lParts, lOK := parseSemverParts(l)
	if cOK && lOK {
		for i := 0; i < 3; i++ {
			if lParts[i] != cParts[i] {
				return lParts[i] > cParts[i]
			}
		}
		return false
	}
	return true
}

func parseSemverParts(s string) ([3]int, bool) {
	var out [3]int
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// CheckGitHubUpdate queries GitHub Releases (with redirect + mirror fallback) for the latest MoFRP version.
func CheckGitHubUpdate(ctx context.Context, sessionPath string, opts UpdateOptions) (*UpdateCheckResult, error) {
	cfg := mergeUpdateConfig(LoadUpdateConfig(sessionPath), opts)
	httpClient, err := newClientUpdateHTTPClient(20*time.Second, cfg.ProxyURL, false)
	if err != nil {
		return nil, err
	}

	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(githubAPIBaseURL, "/"), cfg.GitHubRepo)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MoFRP-Client/"+ClientVersion)

	var latestTag, releaseNotes, publishedAt string

	resp, err := httpClient.Do(req)
	if err == nil && resp.StatusCode == http.StatusOK {
		defer resp.Body.Close()
		var gh struct {
			TagName     string `json:"tag_name"`
			Body        string `json:"body"`
			PublishedAt string `json:"published_at"`
		}
		if decErr := json.NewDecoder(resp.Body).Decode(&gh); decErr == nil && gh.TagName != "" {
			latestTag = strings.TrimSpace(gh.TagName)
			releaseNotes = gh.Body
			publishedAt = gh.PublishedAt
		}
	} else {
		if resp != nil {
			_ = resp.Body.Close()
		}
	}

	if latestTag == "" {
		tag, fbErr := discoverClientLatestTagViaRedirect(ctx, cfg.GitHubRepo, cfg.UseGitHubMirror, cfg.GitHubMirror, cfg.ProxyURL)
		if fbErr != nil {
			if err != nil {
				return nil, fmt.Errorf("failed to query github release: %v (fallback: %v)", err, fbErr)
			}
			return nil, fmt.Errorf("failed to query github release: %v", fbErr)
		}
		latestTag = tag
	}

	mode := strings.TrimSpace(opts.Mode)
	if mode == "" {
		mode = "cli"
	}
	assetName := TargetClientAssetName(mode, runtime.GOOS, runtime.GOARCH)

	component := "client"
	if strings.EqualFold(mode, "desktop") {
		component = "desktop"
	}
	// A release tag that only changed other components must not prompt this
	// binary to reinstall itself. Older releases have no manifest, in which
	// case we keep the version-only behaviour.
	componentChanged := true
	if m, mErr := fetchClientReleaseManifest(ctx, cfg, latestTag); mErr == nil {
		componentChanged = m.Changed(component)
	}

	return &UpdateCheckResult{
		CurrentVersion:   ClientVersion,
		LatestVersion:    latestTag,
		HasUpdate:        IsNewerVersion(ClientVersion, latestTag) && componentChanged,
		Component:        component,
		ComponentChanged: componentChanged,
		ReleaseURL:       fmt.Sprintf("%s/%s/releases/tag/%s", strings.TrimRight(githubWebBaseURL, "/"), cfg.GitHubRepo, latestTag),
		ReleaseNotes:     releaseNotes,
		PublishedAt:      publishedAt,
		AssetName:        assetName,
		GitHubRepo:       cfg.GitHubRepo,
		UseGitHubMirror:  cfg.UseGitHubMirror,
		GitHubMirror:     cfg.GitHubMirror,
		ProxyURL:         cfg.ProxyURL,
	}, nil
}

// fetchClientReleaseManifest loads components.json for a release tag. A
// missing manifest (releases published before manifests existed) is treated as
// "all components changed" by callers.
func fetchClientReleaseManifest(ctx context.Context, cfg UpdateConfig, tag string) (*release.Manifest, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return nil, errors.New("empty release tag")
	}
	raw := fmt.Sprintf(
		"%s/%s/releases/download/%s/components.json",
		strings.TrimRight(githubWebBaseURL, "/"), cfg.GitHubRepo, tag,
	)
	assetURL := applyClientGitHubMirror(raw, cfg.UseGitHubMirror, cfg.GitHubMirror)
	b, err := clientDownloadBytes(ctx, assetURL, cfg.ProxyURL, 15*time.Second)
	if err != nil {
		return nil, err
	}
	return release.ParseManifest(b)
}

func discoverClientLatestTagViaRedirect(ctx context.Context, repo string, useMirror bool, mirrorBase, proxyURL string) (string, error) {
	raw := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(githubWebBaseURL, "/"), repo)
	target := applyClientGitHubMirror(raw, useMirror, mirrorBase)
	noRedirectClient, err := newClientUpdateHTTPClient(20*time.Second, proxyURL, true)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	req.Header.Set("User-Agent", "MoFRP-Client/"+ClientVersion)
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

func clientDownloadBytes(ctx context.Context, rawURL, proxyURL string, timeout time.Duration) ([]byte, error) {
	c, err := newClientUpdateHTTPClient(timeout, proxyURL, false)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MoFRP-Client/"+ClientVersion)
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

func clientDownloadFile(ctx context.Context, rawURL, dst, proxyURL string, timeout time.Duration, onProgress func(done, total int64)) error {
	c, err := newClientUpdateHTTPClient(timeout, proxyURL, false)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MoFRP-Client/"+ClientVersion)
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
	total := resp.ContentLength
	var written int64
	buf := make([]byte, 32*1024)
	lastReport := time.Now()

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				return wErr
			}
			written += int64(n)
			if onProgress != nil && time.Since(lastReport) >= 180*time.Millisecond {
				onProgress(written, total)
				lastReport = time.Now()
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				break
			}
			_ = f.Close()
			return rErr
		}
	}
	if onProgress != nil {
		onProgress(written, total)
	}
	return f.Close()
}

// DownloadVerifiedClientAsset fetches SHA256SUMS and the matching client asset from GitHub Releases,
// verifying SHA-256 before moving into dstPath.
func DownloadVerifiedClientAsset(
	ctx context.Context,
	sessionPath string,
	opts UpdateOptions,
	dstDir string,
	onProgress func(UpdateProgress),
) (*UpdateApplyResult, error) {
	emit := func(p UpdateProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	cfg := mergeUpdateConfig(LoadUpdateConfig(sessionPath), opts)
	if _, err := ValidateUpdateProxyURL(cfg.ProxyURL); err != nil {
		return nil, err
	}

	mode := strings.TrimSpace(opts.Mode)
	if mode == "" {
		mode = "cli"
	}
	assetName := TargetClientAssetName(mode, runtime.GOOS, runtime.GOARCH)
	tag := strings.TrimSpace(opts.Tag)

	if tag == "" {
		emit(UpdateProgress{
			Active:    true,
			Stage:     "checking",
			AssetName: assetName,
			Message:   "正在检查 GitHub 最新版本...",
		})
		chk, err := CheckGitHubUpdate(ctx, sessionPath, opts)
		if err != nil {
			return nil, err
		}
		tag = chk.LatestVersion
	}
	if tag == "" {
		return nil, errors.New("target release tag is empty")
	}

	baseRaw := fmt.Sprintf("%s/%s/releases/download/%s/", strings.TrimRight(githubWebBaseURL, "/"), cfg.GitHubRepo, tag)
	sumsURL := applyClientGitHubMirror(baseRaw+"SHA256SUMS", cfg.UseGitHubMirror, cfg.GitHubMirror)

	emit(UpdateProgress{
		Active:    true,
		Stage:     "downloading",
		Version:   tag,
		AssetName: assetName,
		Message:   "正在获取 SHA256SUMS 校验清单...",
	})
	sumsBytes, err := clientDownloadBytes(ctx, sumsURL, cfg.ProxyURL, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("download SHA256SUMS failed: %w", err)
	}
	sums := crypto.ParseSHA256Sums(string(sumsBytes))
	expectedSHA := sums[assetName]
	if expectedSHA == "" {
		return nil, fmt.Errorf("release %s does not include %s in SHA256SUMS", tag, assetName)
	}

	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}
	dstPath := filepath.Join(dstDir, assetName)

	// Reuse already-downloaded file if SHA-256 matches
	if err := crypto.VerifySHA256(dstPath, expectedSHA); err == nil {
		info, _ := os.Stat(dstPath)
		var size int64
		if info != nil {
			size = info.Size()
		}
		emit(UpdateProgress{
			Active:          false,
			Stage:           "ready",
			Version:         tag,
			AssetName:       assetName,
			DownloadedBytes: size,
			TotalBytes:      size,
			Message:         fmt.Sprintf("%s 已就绪（SHA-256 校验通过）", assetName),
			InstallerPath:   dstPath,
		})
		return &UpdateApplyResult{
			Version:       tag,
			AssetName:     assetName,
			SHA256:        expectedSHA,
			Mode:          mode,
			InstallerPath: dstPath,
		}, nil
	}

	assetURL := applyClientGitHubMirror(baseRaw+assetName, cfg.UseGitHubMirror, cfg.GitHubMirror)
	tmpPath := dstPath + ".tmp"
	_ = os.Remove(tmpPath)

	emit(UpdateProgress{
		Active:    true,
		Stage:     "downloading",
		Version:   tag,
		AssetName: assetName,
		Message:   fmt.Sprintf("正在下载 %s (%s)...", assetName, tag),
	})

	err = clientDownloadFile(ctx, assetURL, tmpPath, cfg.ProxyURL, 15*time.Minute, func(done, total int64) {
		emit(UpdateProgress{
			Active:          true,
			Stage:           "downloading",
			Version:         tag,
			AssetName:       assetName,
			DownloadedBytes: done,
			TotalBytes:      total,
			Message:         fmt.Sprintf("正在下载 %s (%s)...", assetName, tag),
		})
	})
	if err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("download %s failed: %w", assetName, err)
	}

	emit(UpdateProgress{
		Active:    true,
		Stage:     "verifying",
		Version:   tag,
		AssetName: assetName,
		Message:   "正在校验 SHA-256 完整性...",
	})
	if err := crypto.VerifySHA256(tmpPath, expectedSHA); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("sha256 verify failed: %w", err)
	}

	if !strings.HasSuffix(assetName, ".exe") {
		_ = os.Chmod(tmpPath, 0o755)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("stage downloaded file: %w", err)
	}

	info, _ := os.Stat(dstPath)
	var size int64
	if info != nil {
		size = info.Size()
	}

	emit(UpdateProgress{
		Active:          false,
		Stage:           "ready",
		Version:         tag,
		AssetName:       assetName,
		DownloadedBytes: size,
		TotalBytes:      size,
		Message:         fmt.Sprintf("%s 下载并校验完成", assetName),
		InstallerPath:   dstPath,
	})

	return &UpdateApplyResult{
		Version:       tag,
		AssetName:     assetName,
		SHA256:        expectedSHA,
		Mode:          mode,
		InstallerPath: dstPath,
	}, nil
}

// SelfUpdateCLI downloads, verifies, and atomically replaces the currently running mofrp-client executable.
func SelfUpdateCLI(
	ctx context.Context,
	sessionPath string,
	opts UpdateOptions,
	onProgress func(UpdateProgress),
) (*UpdateApplyResult, error) {
	opts.Mode = "cli"
	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	stageDir := filepath.Join(os.TempDir(), "mofrp-client-update")
	res, err := DownloadVerifiedClientAsset(ctx, sessionPath, opts, stageDir, onProgress)
	if err != nil {
		return nil, err
	}

	if err := replaceExecutable(res.InstallerPath, exePath, res.SHA256); err != nil {
		return nil, err
	}
	_ = os.Remove(res.InstallerPath)
	res.ReplacedPath = exePath
	res.InstallerPath = ""

	if onProgress != nil {
		onProgress(UpdateProgress{
			Active:    false,
			Stage:     "replaced",
			Version:   res.Version,
			AssetName: res.AssetName,
			Message:   fmt.Sprintf("客户端已更新至 %s", res.Version),
		})
	}
	return res, nil
}

func replaceExecutable(srcPath, targetPath, expectedSHA string) error {
	// Clean up any leftover .old binary from a previous Windows update
	oldPath := targetPath + ".old"
	_ = os.Remove(oldPath)

	tmpTarget := targetPath + ".new"
	_ = os.Remove(tmpTarget)
	if err := copyExecutableFile(srcPath, tmpTarget, 0o755); err != nil {
		return fmt.Errorf("stage new binary: %w", err)
	}
	if err := crypto.VerifySHA256(tmpTarget, expectedSHA); err != nil {
		_ = os.Remove(tmpTarget)
		return err
	}

	if runtime.GOOS == "windows" {
		// Windows allows renaming a running .exe out of the way before placing the new binary.
		if err := os.Rename(targetPath, oldPath); err != nil {
			_ = os.Remove(tmpTarget)
			return fmt.Errorf("move current windows executable aside: %w", err)
		}
		if err := os.Rename(tmpTarget, targetPath); err != nil {
			// Best-effort rollback
			_ = os.Rename(oldPath, targetPath)
			_ = os.Remove(tmpTarget)
			return fmt.Errorf("install new windows executable: %w", err)
		}
		return nil
	}

	if err := os.Rename(tmpTarget, targetPath); err != nil {
		_ = os.Remove(tmpTarget)
		return fmt.Errorf("replace executable failed (check permissions): %w", err)
	}
	return nil
}

func copyExecutableFile(src, dst string, mode os.FileMode) error {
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

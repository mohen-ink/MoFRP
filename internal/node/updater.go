package node

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"mofrp/pkg/crypto"
	"mofrp/pkg/protocol"
	"mofrp/pkg/version"
)

func (a *Agent) handleSelfUpdate(ctx context.Context, task protocol.NodeSelfUpdatePayload, requestRestart func()) {
	if !a.updating.CompareAndSwap(false, true) {
		log.Printf("[node] OTA update already in progress, ignoring duplicate command")
		return
	}
	defer a.updating.Store(false)

	report := func(status, msg string) {
		_ = a.SendEvent(protocol.TypeNodeUpdateStatus, protocol.NodeUpdateStatusPayload{
			NodeID:  a.NodeID,
			Status:  status,
			Message: msg,
			Version: task.Version,
		})
	}

	log.Printf("[node] starting OTA self-update to %s (primary=%s)", task.Version, task.DownloadURL)
	report("downloading", "正在下载节点新版本 "+task.Version)

	exePath, err := os.Executable()
	if err != nil {
		report("failed", "resolve executable: "+err.Error())
		return
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	tmpPath := exePath + ".ota.tmp"
	_ = os.Remove(tmpPath)

	dlErr := downloadToFile(ctx, task.DownloadURL, tmpPath)
	if dlErr != nil && task.FallbackURL != "" {
		log.Printf("[node] primary download failed (%v), trying fallback %s", dlErr, task.FallbackURL)
		report("downloading", "主下载源失败，正在尝试回退源...")
		dlErr = downloadToFile(ctx, task.FallbackURL, tmpPath)
	}
	if dlErr != nil {
		_ = os.Remove(tmpPath)
		log.Printf("[node] OTA download failed: %v", dlErr)
		report("failed", "下载失败: "+dlErr.Error())
		return
	}

	report("verifying", "正在校验 SHA-256 完整性")
	if err := crypto.VerifySHA256(tmpPath, task.SHA256); err != nil {
		_ = os.Remove(tmpPath)
		log.Printf("[node] OTA sha256 verify failed: %v", err)
		report("failed", "校验失败: "+err.Error())
		return
	}

	if err := os.Chmod(tmpPath, 0o755); err != nil {
		_ = os.Remove(tmpPath)
		report("failed", "chmod failed: "+err.Error())
		return
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		log.Printf("[node] OTA atomic replace failed: %v", err)
		report("failed", "替换二进制失败: "+err.Error())
		return
	}

	log.Printf("[node] OTA binary replaced successfully (%s), restarting via systemd...", task.Version)
	report("restarting", "更新完成，正在重启节点服务")
	time.Sleep(500 * time.Millisecond)
	if requestRestart != nil {
		requestRestart()
	}
}

func downloadToFile(ctx context.Context, rawURL, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MoFRP-Node/"+version.Version)

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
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

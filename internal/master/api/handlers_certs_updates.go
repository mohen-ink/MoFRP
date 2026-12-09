package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"mofrp/internal/master/service"
	"mofrp/pkg/release"
	"mofrp/pkg/version"
)

// --- Public Built-in Download Repository & One-Click Node Installer ---

func (s *Server) handleDownloadAsset(c *gin.Context) {
	name := strings.TrimSpace(c.Param("filename"))
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}
	fullPath := filepath.Join(s.Svc.DownloadsDir, name)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		c.JSON(http.StatusNotFound, gin.H{"error": "file not found in master download repository"})
		return
	}
	c.FileAttachment(fullPath, name)
}

func (s *Server) handleInstallNodeScript(c *gin.Context) {
	masterBase := resolveRequestBaseURL(c)
	cfg, _ := s.Svc.Store.GetSettings()
	repo := "mohen-ink/MoFRP"
	mirror := "https://ghfast.top/"
	useMirror := "1"
	if cfg != nil {
		if strings.TrimSpace(cfg.GitHubRepo) != "" {
			repo = strings.TrimSpace(cfg.GitHubRepo)
		}
		if strings.TrimSpace(cfg.GitHubMirror) != "" {
			mirror = strings.TrimSpace(cfg.GitHubMirror)
		}
		if !cfg.UseGitHubMirror {
			useMirror = "0"
		}
		if strings.TrimSpace(cfg.DownloadBaseURL) != "" {
			masterBase = strings.TrimRight(strings.TrimSpace(cfg.DownloadBaseURL), "/")
		}
	}

	script := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

# MoFRP Node One-Click Installer (served by Master %s)
MASTER_URL="%s"
GITHUB_REPO="%s"
MIRROR_URL="%s"
USE_MIRROR="%s"
INSTALL_DIR="/opt/mofrp"
NODE_ID=""
NODE_SECRET=""
FORCE_DIRECT="0"
FORCE_GHFAST="0"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --master) MASTER_URL="$2"; shift 2 ;;
    --node-id) NODE_ID="$2"; shift 2 ;;
    --secret) NODE_SECRET="$2"; shift 2 ;;
    --ghfast) FORCE_GHFAST="1"; shift ;;
    --direct) FORCE_DIRECT="1"; shift ;;
    --mirror) MIRROR_URL="$2"; FORCE_GHFAST="1"; shift 2 ;;
    --dir) INSTALL_DIR="$2"; shift 2 ;;
    *) shift ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "[MoFRP] 请使用 root / sudo 运行此安装脚本" >&2
  exit 1
fi

if [[ -z "$NODE_ID" || -z "$NODE_SECRET" ]]; then
  echo "[MoFRP] 缺少必填参数: --node-id <ID> --secret <SECRET>" >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "[MoFRP] 不支持的架构: $ARCH_RAW" >&2; exit 1 ;;
esac

ASSET="mofrp-node-linux-${ARCH}"
mkdir -p "$INSTALL_DIR"
TMP_BIN="${INSTALL_DIR}/${ASSET}.tmp"

download_file() {
  local url="$1"
  local out="$2"
  echo "[MoFRP] 正在下载: $url"
  curl -fL --connect-timeout 10 --retry 2 "$url" -o "$out"
}

DOWNLOADED="0"
MASTER_CLEAN="${MASTER_URL%%/}"

# 1) 优先从 Master 内置下载仓拉取
if download_file "${MASTER_CLEAN}/downloads/${ASSET}" "$TMP_BIN"; then
  DOWNLOADED="1"
else
  echo "[MoFRP] Master 内置下载仓暂未命中，准备回退至 GitHub Releases..."
  if [[ "$FORCE_DIRECT" == "1" ]]; then
    USE_MIRROR="0"
  elif [[ "$FORCE_GHFAST" == "1" ]]; then
    USE_MIRROR="1"
  elif [[ -t 0 ]]; then
    read -r -p "[MoFRP] 是否使用 GitHub 加速源 (${MIRROR_URL})? [Y/n]: " ans || true
    case "${ans:-Y}" in
      n|N) USE_MIRROR="0" ;;
      *) USE_MIRROR="1" ;;
    esac
  fi

  GH_URL="https://github.com/${GITHUB_REPO}/releases/latest/download/${ASSET}"
  if [[ "$USE_MIRROR" == "1" ]]; then
    GH_URL="${MIRROR_URL%%/}/${GH_URL}"
  fi
  if download_file "$GH_URL" "$TMP_BIN"; then
    DOWNLOADED="1"
  fi
fi

if [[ "$DOWNLOADED" != "1" ]]; then
  echo "[MoFRP] 下载 ${ASSET} 失败，请检查网络或先在 Master 后台同步下载仓" >&2
  rm -f "$TMP_BIN"
  exit 1
fi

chmod +x "$TMP_BIN"
mv -f "$TMP_BIN" "${INSTALL_DIR}/mofrp-node"

cat > /etc/systemd/system/mofrp-node.service <<EOF
[Unit]
Description=MoFRP In-Memory FRP Server Node
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
ExecStart=${INSTALL_DIR}/mofrp-node --master ${MASTER_CLEAN} --node-id ${NODE_ID} --secret ${NODE_SECRET}
Restart=always
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now mofrp-node
systemctl restart mofrp-node

echo ""
echo "=================================================="
echo " MoFRP Node #${NODE_ID} 安装并启动完成 (${ARCH})"
echo " Master: ${MASTER_CLEAN}"
echo " 日志查看: journalctl -u mofrp-node -f"
echo "=================================================="
`, version.Version, masterBase, repo, mirror, useMirror)

	c.Header("Content-Type", "text/x-shellscript; charset=utf-8")
	c.String(http.StatusOK, script)
}

func resolveRequestBaseURL(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := c.GetHeader("X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}
	return strings.TrimRight(scheme+"://"+host, "/")
}

// --- DNS Providers & Certificates (Admin) ---

func (s *Server) handleListDNSProviders(c *gin.Context) {
	list, err := s.Svc.ListDNSProviders()
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"providers": list})
}

func (s *Server) handleCreateDNSProvider(c *gin.Context) {
	actor := currentUser(c)
	var in service.DNSProviderInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	prov, err := s.Svc.CreateDNSProvider(actor.ID, actor.Username, in, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"provider": prov})
}

func (s *Server) handleDeleteDNSProvider(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := s.Svc.DeleteDNSProvider(actor.ID, actor.Username, id, c.ClientIP()); err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleListCertificates(c *gin.Context) {
	list, err := s.Svc.ListCertificates()
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"certificates": list})
}

func (s *Server) handleIssueCertificate(c *gin.Context) {
	actor := currentUser(c)
	var body struct {
		NodeID     uint `json:"node_id"`
		ProviderID uint `json:"provider_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.NodeID == 0 || body.ProviderID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "node_id and provider_id are required"})
		return
	}
	cert, err := s.Svc.IssueNodeWildcardCert(actor.ID, actor.Username, body.NodeID, body.ProviderID, c.ClientIP())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "certificate": cert})
		return
	}
	c.JSON(http.StatusOK, gin.H{"certificate": cert})
}

func (s *Server) handleUploadManualCertificate(c *gin.Context) {
	actor := currentUser(c)
	var body struct {
		NodeID  uint   `json:"node_id"`
		CertPEM string `json:"cert_pem"`
		KeyPEM  string `json:"key_pem"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.NodeID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "node_id, cert_pem and key_pem are required"})
		return
	}
	cert, err := s.Svc.UploadManualCert(actor.ID, actor.Username, body.NodeID, body.CertPEM, body.KeyPEM, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"certificate": cert})
}

func (s *Server) handleRenewCertificate(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	cert, err := s.Svc.RenewCert(actor.ID, actor.Username, id, c.ClientIP())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "certificate": cert})
		return
	}
	c.JSON(http.StatusOK, gin.H{"certificate": cert})
}

func (s *Server) handleDeleteCertificate(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := s.Svc.DeleteCert(actor.ID, actor.Username, id, c.ClientIP()); err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// --- System Updates, Built-in Download Repository & Node OTA (Admin) ---

func (s *Server) handleSystemVersion(c *gin.Context) {
	cfg, _ := s.Svc.Store.GetSettings()
	items, syncedVer, _ := s.Svc.ListDownloads()
	resp := gin.H{
		"version":        version.Version,
		"synced_version": syncedVer,
		"downloads":      items,
	}
	if cfg != nil {
		resp["github_repo"] = cfg.GitHubRepo
		resp["github_mirror"] = cfg.GitHubMirror
		resp["use_github_mirror"] = cfg.UseGitHubMirror
		resp["update_proxy_url"] = cfg.UpdateProxyURL
		resp["download_base_url"] = cfg.DownloadBaseURL
		if cfg.SyncedComponents != "" {
			var comps release.Components
			if err := json.Unmarshal([]byte(cfg.SyncedComponents), &comps); err == nil {
				resp["synced_components"] = comps
			}
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (s *Server) handleCheckUpdate(c *gin.Context) {
	var useMirror *bool
	if v := c.Query("use_mirror"); v != "" {
		b := v == "1" || strings.EqualFold(v, "true")
		useMirror = &b
	}
	mirror := c.Query("mirror")
	var proxyURL *string
	if v, ok := c.GetQuery("proxy_url"); ok {
		proxyURL = &v
	}
	res, err := s.Svc.CheckLatestRelease(useMirror, mirror, proxyURL)
	if err != nil {
		if errors.Is(err, service.ErrBadRequest) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleSyncDownloads(c *gin.Context) {
	actor := currentUser(c)
	var body struct {
		Tag       string  `json:"tag"`
		UseMirror *bool   `json:"use_mirror"`
		MirrorURL string  `json:"mirror_url"`
		ProxyURL  *string `json:"proxy_url"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := s.Svc.SyncReleaseBinaries(body.Tag, body.UseMirror, body.MirrorURL, body.ProxyURL)
	if err != nil {
		if errors.Is(err, service.ErrBadRequest) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "system.sync_downloads", res.Version, fmt.Sprintf("synced=%d skipped=%d", len(res.Synced), len(res.Skipped)), c.ClientIP())
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleSelfUpdateMaster(c *gin.Context) {
	actor := currentUser(c)
	var body struct {
		Tag       string  `json:"tag"`
		UseMirror *bool   `json:"use_mirror"`
		MirrorURL string  `json:"mirror_url"`
		ProxyURL  *string `json:"proxy_url"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := s.Svc.SelfUpdateMaster(actor.ID, actor.Username, body.Tag, body.UseMirror, body.MirrorURL, body.ProxyURL, c.ClientIP())
	if err != nil {
		if errors.Is(err, service.ErrBadRequest) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleListDownloads(c *gin.Context) {
	items, syncedVer, err := s.Svc.ListDownloads()
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"synced_version": syncedVer,
		"downloads":      items,
	})
}

func (s *Server) handleNodeOTAUpdate(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	masterBase := resolveRequestBaseURL(c)
	payload, err := s.Svc.TriggerNodeOTAUpdate(actor.ID, actor.Username, id, masterBase, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "task": payload})
}

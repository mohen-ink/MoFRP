#!/usr/bin/env bash
set -euo pipefail

# MoFRP Linux Native One-Click Installer (systemd)
# Supports: master | node | uninstall
# Binary download priority: local directory / Master /downloads/ -> GitHub Releases (optional ghfast mirror)

GITHUB_REPO="mohen-ink/MoFRP"
MIRROR_URL="https://ghfast.top/"
INSTALL_DIR="/opt/mofrp"
LISTEN_ADDR=":7500"
MASTER_URL=""
NODE_ID=""
NODE_SECRET=""
LOCAL_DIR=""
VERSION_TAG="latest"
MIRROR_MODE="ask" # ask | ghfast | direct
ACTION=""

usage() {
  cat <<'EOF'
MoFRP Linux 一键部署脚本 (systemd)

用法:
  sudo bash install.sh master [选项]
  sudo bash install.sh node --master <URL> --node-id <ID> --secret <SECRET> [选项]
  sudo bash install.sh uninstall

常用选项:
  --listen <addr>      Master 监听地址（默认 :7500）
  --dir <path>         安装目录（默认 /opt/mofrp）
  --local-dir <path>   优先从此本地目录查找二进制（默认自动检查当前目录与 ./bin/linux-<arch>）
  --master <url>       Node 连接的 Master 地址（同时优先从 <url>/downloads/ 拉取二进制）
  --node-id <id>       Node ID（Master 面板新增节点后获取）
  --secret <secret>    Node 密钥（Master 面板新增节点后获取）
  --ghfast             回退 GitHub 时自动启用 ghfast.top 加速源（不交互询问）
  --direct             回退 GitHub 时直连 GitHub（不使用加速源）
  --mirror <url>       自定义 GitHub 加速源前缀（默认 https://ghfast.top/）
  --version <tag>      指定 Release 版本（如 v0.1.0，默认 latest）
  -h, --help           显示帮助
EOF
}

if [[ $# -gt 0 ]]; then
  case "$1" in
    master|node|uninstall)
      ACTION="$1"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
  esac
fi

while [[ $# -gt 0 ]]; do
  case "$1" in
    --listen) LISTEN_ADDR="$2"; shift 2 ;;
    --dir) INSTALL_DIR="$2"; shift 2 ;;
    --local-dir) LOCAL_DIR="$2"; shift 2 ;;
    --master) MASTER_URL="$2"; shift 2 ;;
    --node-id) NODE_ID="$2"; shift 2 ;;
    --secret) NODE_SECRET="$2"; shift 2 ;;
    --ghfast) MIRROR_MODE="ghfast"; shift ;;
    --direct) MIRROR_MODE="direct"; shift ;;
    --mirror) MIRROR_URL="$2"; MIRROR_MODE="ghfast"; shift 2 ;;
    --repo) GITHUB_REPO="$2"; shift 2 ;;
    --version) VERSION_TAG="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "[MoFRP] 未知参数: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "[MoFRP] 请使用 root 或 sudo 运行此脚本" >&2
  exit 1
fi

prompt_tty() {
  local prompt="$1"
  local default_val="${2:-}"
  local reply=""
  if [[ -r /dev/tty ]]; then
    read -r -p "$prompt" reply < /dev/tty || true
  elif [[ -t 0 ]]; then
    read -r -p "$prompt" reply || true
  fi
  if [[ -z "$reply" ]]; then
    echo "$default_val"
  else
    echo "$reply"
  fi
}

detect_arch() {
  local raw
  raw="$(uname -m)"
  case "$raw" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) echo "[MoFRP] 不支持的 CPU 架构: $raw" >&2; exit 1 ;;
  esac
}

decide_github_mirror() {
  if [[ "$MIRROR_MODE" == "ghfast" ]]; then
    echo "1"
    return
  fi
  if [[ "$MIRROR_MODE" == "direct" ]]; then
    echo "0"
    return
  fi
  if [[ -r /dev/tty || -t 0 ]]; then
    local ans
    ans="$(prompt_tty "[MoFRP] 即将从 GitHub 下载，是否使用加速源 (${MIRROR_URL})? [Y/n]: " "Y")"
    case "$ans" in
      n|N|no|NO) echo "0" ;;
      *) echo "1" ;;
    esac
  else
    echo "1"
  fi
}

download_url() {
  local url="$1"
  local out="$2"
  echo "[MoFRP] 正在下载: $url"
  if command -v curl >/dev/null 2>&1; then
    curl -fL --connect-timeout 12 --retry 2 "$url" -o "$out"
  elif command -v wget >/dev/null 2>&1; then
    wget -q --timeout=15 -O "$out" "$url"
  else
    echo "[MoFRP] 未找到 curl 或 wget，请先安装其中之一" >&2
    return 1
  fi
}

fetch_binary() {
  local role="$1" # master or node
  local arch="$2"
  local dest="$3"
  local asset="mofrp-${role}-linux-${arch}"
  local tmp="${dest}.tmp"

  # 1) 优先查找本地已有二进制
  local candidates=()
  if [[ -n "$LOCAL_DIR" ]]; then
    candidates+=("${LOCAL_DIR}/${asset}" "${LOCAL_DIR}/mofrp-${role}")
  fi
  candidates+=(
    "./${asset}"
    "./mofrp-${role}"
    "./bin/linux-${arch}/mofrp-${role}"
    "${INSTALL_DIR}/data/downloads/${asset}"
  )
  for c in "${candidates[@]}"; do
    if [[ -f "$c" && -s "$c" ]]; then
      echo "[MoFRP] 命中本地二进制: $c"
      cp -f "$c" "$tmp"
      chmod +x "$tmp"
      mv -f "$tmp" "$dest"
      return 0
    fi
  done

  # 2) Node 模式优先从 Master 内置下载仓拉取
  if [[ "$role" == "node" && -n "$MASTER_URL" ]]; then
    local master_clean="${MASTER_URL%%/}"
    if download_url "${master_clean}/downloads/${asset}" "$tmp"; then
      chmod +x "$tmp"
      mv -f "$tmp" "$dest"
      return 0
    fi
    echo "[MoFRP] Master 内置下载仓未命中，回退至 GitHub Releases..."
  fi

  # 3) 回退 GitHub Releases（询问/遵循 ghfast 加速源）
  local use_mirror
  use_mirror="$(decide_github_mirror)"
  local gh_base
  if [[ "$VERSION_TAG" == "latest" ]]; then
    gh_base="https://github.com/${GITHUB_REPO}/releases/latest/download"
  else
    gh_base="https://github.com/${GITHUB_REPO}/releases/download/${VERSION_TAG}"
  fi
  local url="${gh_base}/${asset}"
  if [[ "$use_mirror" == "1" ]]; then
    url="${MIRROR_URL%%/}/${url}"
  fi

  if download_url "$url" "$tmp"; then
    chmod +x "$tmp"
    mv -f "$tmp" "$dest"
    return 0
  fi

  rm -f "$tmp"
  echo "[MoFRP] 下载 ${asset} 失败，请检查网络连接或手动放入当前目录后重试" >&2
  return 1
}

install_master() {
  local arch
  arch="$(detect_arch)"
  mkdir -p "${INSTALL_DIR}/data/downloads"

  fetch_binary "master" "$arch" "${INSTALL_DIR}/mofrp-master"

  cat > /etc/systemd/system/mofrp-master.service <<EOF
[Unit]
Description=MoFRP Control Plane Master Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
ExecStart=${INSTALL_DIR}/mofrp-master --listen ${LISTEN_ADDR} --db ${INSTALL_DIR}/data/mofrp.db --downloads-dir ${INSTALL_DIR}/data/downloads
Restart=always
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload
  systemctl enable --now mofrp-master
  systemctl restart mofrp-master

  sleep 2
  local host_ip
  host_ip="$(hostname -I 2>/dev/null | awk '{print $1}')"
  [[ -z "$host_ip" ]] && host_ip="127.0.0.1"
  local port="${LISTEN_ADDR##*:}"

  echo ""
  echo "============================================================"
  echo "  MoFRP Master 安装并启动完成 (${arch})"
  echo "  管理控制台: http://${host_ip}:${port}"
  echo "  数据与下载仓: ${INSTALL_DIR}/data"
  echo "  查看实时日志: journalctl -u mofrp-master -f"
  local init_line
  init_line="$(journalctl -u mofrp-master -n 30 --no-pager 2>/dev/null | grep 'Initial Admin Created' | tail -n 1 || true)"
  if [[ -n "$init_line" ]]; then
    echo "  初始账号密码: ${init_line#*Initial Admin Created -> }"
  else
    echo "  初始账号密码: （已有数据库，继续沿用原账号密码）"
  fi
  echo "============================================================"
}

install_node() {
  local arch
  arch="$(detect_arch)"

  if [[ -z "$MASTER_URL" ]]; then
    MASTER_URL="$(prompt_tty "[MoFRP] 请输入 Master 地址（如 http://1.2.3.4:7500）: ")"
  fi
  if [[ -z "$NODE_ID" ]]; then
    NODE_ID="$(prompt_tty "[MoFRP] 请输入节点 ID（在 Master 面板新增节点获取）: ")"
  fi
  if [[ -z "$NODE_SECRET" ]]; then
    NODE_SECRET="$(prompt_tty "[MoFRP] 请输入节点 Secret: ")"
  fi
  if [[ -z "$MASTER_URL" || -z "$NODE_ID" || -z "$NODE_SECRET" ]]; then
    echo "[MoFRP] --master、--node-id 和 --secret 均为必填项" >&2
    exit 1
  fi

  local master_clean="${MASTER_URL%%/}"
  mkdir -p "${INSTALL_DIR}"
  fetch_binary "node" "$arch" "${INSTALL_DIR}/mofrp-node"

  cat > /etc/systemd/system/mofrp-node.service <<EOF
[Unit]
Description=MoFRP In-Memory FRP Server Node
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
ExecStart=${INSTALL_DIR}/mofrp-node --master ${master_clean} --node-id ${NODE_ID} --secret ${NODE_SECRET}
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
  echo "============================================================"
  echo "  MoFRP Node #${NODE_ID} 安装并启动完成 (${arch})"
  echo "  Master 地址: ${master_clean}"
  echo "  查看实时日志: journalctl -u mofrp-node -f"
  echo "============================================================"
}

uninstall_all() {
  for svc in mofrp-master mofrp-node; do
    if systemctl list-unit-files | grep -q "^${svc}.service"; then
      systemctl disable --now "$svc" || true
      rm -f "/etc/systemd/system/${svc}.service"
      echo "[MoFRP] 已卸载服务: ${svc}"
    fi
  done
  systemctl daemon-reload
  rm -f "${INSTALL_DIR}/mofrp-master" "${INSTALL_DIR}/mofrp-node"
  echo "[MoFRP] 二进制已清理（数据目录 ${INSTALL_DIR}/data 已保留，如需彻底删除请手动 rm -rf ${INSTALL_DIR}）"
}

if [[ -z "$ACTION" ]]; then
  echo "请选择要执行的操作:"
  echo "  1) 安装 / 更新 MoFRP Master（管理端）"
  echo "  2) 安装 / 更新 MoFRP Node（FRP 节点）"
  echo "  3) 卸载 MoFRP systemd 服务"
  choice="$(prompt_tty "请输入编号 [1-3] (默认 1): " "1")"
  case "$choice" in
    1) ACTION="master" ;;
    2) ACTION="node" ;;
    3) ACTION="uninstall" ;;
    *) echo "无效选项" >&2; exit 1 ;;
  esac
fi

case "$ACTION" in
  master) install_master ;;
  node) install_node ;;
  uninstall) uninstall_all ;;
esac

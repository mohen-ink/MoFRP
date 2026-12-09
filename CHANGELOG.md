# Changelog

All notable changes to **MoFRP** will be documented in this file.

## [v0.1.0] - 2026-12-09

### Features
- **完整三端架构（源码级内存嵌入 FRP v0.72.0）**：支持 `mofrp-master` 管理服务端、`mofrp-node` 内存节点、`mofrp-client` 无头客户端，以及内嵌 React 极简管理控制台与 Windows Tauri v2 系统托盘客户端；客户端与节点全程纯内存运行，不落盘 `frpc.toml` / `frps.toml`。
- **零信任认证与安全限流**：支持账号密码登录自动绑定可吊销设备会话、30 秒一次性 HMAC 连接令牌、控制通道心跳联动与服务端强制带宽限速及流量配额自动截断。
- **Master 零配置持久化**：首次启动自动生成并持久化 JWT、连接令牌与数据加密密钥至 SQLite，重启不失效。
- **内置泛域名证书管理与节点纯内存 HTTPS 终结**：Master 面板支持配置 Cloudflare DNS API Token（AES-256-GCM 加密存储），基于 ACME DNS-01 自动签发并提前 30 天自动续签 `*.node.domain` Let's Encrypt 证书；证书经 WebSocket 下发至节点内存热加载，节点内置轻量 HTTPS 反向代理终结 TLS（支持 WebSocket），免装 Nginx / Caddy。
- **Master 在线自更新、内置多平台下载仓与节点一键 OTA 更新**：支持直连或 GitHub 加速源（默认 `https://ghfast.top/`）拉取全平台 Release 产物并校验 `SHA256SUMS` 存入 `data/downloads/`；面板一键更新 Master 及在线节点，节点默认从 Master 内置下载仓拉取对应架构二进制并原子替换重启。
- **Linux 原生一键安装脚本与全平台自动发布**：提供 `scripts/install.sh` 及 Master 托管的 `/install-node.sh`（自动识别 `amd64`/`arm64`、配置 `systemd`，下载优先本地/Master 并可交互选择 `ghfast` 加速源）；配置 GitHub Actions 自动构建 Linux `amd64`/`arm64`、Windows `amd64` 及 Windows Tauri NSIS 安装包。

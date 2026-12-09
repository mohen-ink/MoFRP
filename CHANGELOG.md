# Changelog

All notable changes to **MoFRP** will be documented in this file.

## [v0.1.1] - 2026-12-09

### 修复
- **管理员权限保护**：禁止管理员将自己降级为普通用户、禁用或删除自己，并在事务内强制保证系统至少保留一名启用状态的管理员；前端成员管理页同步锁定相关操作按钮并标记当前账号。

### 新增
- **支持修改用户名**：管理员可在「成员与配额」修改任意用户的用户名（3–32 字符，含唯一性校验与审计日志）；所有登录用户也可通过侧边栏底部点击用户名自助修改（`PUT /api/auth/profile`），修改后自动刷新 JWT 会话。
- **Master 更新代理配置**：系统设置与版本更新服务新增 `update_proxy_url` 配置项，支持 `http://`、`https://`、`socks5://`、`socks5h://` 代理协议，Master 检查更新、同步内置下载仓及在线自更新均自动走所配代理；系统设置页更新卡片新增独立「保存更新配置」按钮。

## [v0.1.0] - 2026-12-09

### Features
- **完整三端架构（源码级内存嵌入 FRP v0.72.0）**：支持 `mofrp-master` 管理服务端、`mofrp-node` 内存节点、`mofrp-client` 无头客户端，以及内嵌 React 极简管理控制台与 Windows Tauri v2 系统托盘客户端；客户端与节点全程纯内存运行，不落盘 `frpc.toml` / `frps.toml`。
- **零信任认证与安全限流**：支持账号密码登录自动绑定可吊销设备会话、30 秒一次性 HMAC 连接令牌、控制通道心跳联动与服务端强制带宽限速及流量配额自动截断。
- **Master 零配置持久化**：首次启动自动生成并持久化 JWT、连接令牌与数据加密密钥至 SQLite，重启不失效。
- **内置泛域名证书管理与节点纯内存 HTTPS 终结**：Master 面板支持配置 Cloudflare DNS API Token（AES-256-GCM 加密存储），基于 ACME DNS-01 自动签发并提前 30 天自动续签 `*.node.domain` Let's Encrypt 证书；证书经 WebSocket 下发至节点内存热加载，节点内置轻量 HTTPS 反向代理终结 TLS（支持 WebSocket），免装 Nginx / Caddy。
- **Master 在线自更新、内置多平台下载仓与节点一键 OTA 更新**：支持直连或 GitHub 加速源（默认 `https://ghfast.top/`）拉取全平台 Release 产物并校验 `SHA256SUMS` 存入 `data/downloads/`；面板一键更新 Master 及在线节点，节点默认从 Master 内置下载仓拉取对应架构二进制并原子替换重启。
- **Linux 原生一键安装脚本与全平台自动发布**：提供 `scripts/install.sh` 及 Master 托管的 `/install-node.sh`（自动识别 `amd64`/`arm64`、配置 `systemd`，下载优先本地/Master 并可交互选择 `ghfast` 加速源）；配置 GitHub Actions 自动构建 Linux `amd64`/`arm64`、Windows `amd64` 及 Windows Tauri NSIS 安装包。

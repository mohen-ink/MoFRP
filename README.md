# MoFRP

**MoFRP** 是一套面向团队与自托管场景的完整内网穿透（FRP）管理平台，源码级嵌入最新版 [`fatedier/frp`](https://github.com/fatedier/frp)（`v0.72.0`）。管理服务端、FRP 节点与客户端全程 **纯内存运行**，**不向磁盘写入 `frpc.toml` / `frps.toml` 或私钥明文**，配合简约暖中性管理面板、自动泛域名 HTTPS 与一键在线更新，开箱即用。

---

## 核心特性

- **零配置一键部署**：Linux 一条命令装好 Master 与 Node（原生 `systemd`），SQLite 自动持久化密钥，重启不掉登录态。
- **零信任防窃用**：账号密码登录自动绑定可吊销设备会话、30 秒一次性连接令牌、控制通道心跳联动、服务端强制带宽限速与流量配额自动截断。
- **内置泛域名证书管理 + 免 Nginx/Caddy 自动 HTTPS**：在 Master 面板配置 Cloudflare DNS API Token（AES-256-GCM 加密存储），自动为节点签发并提前 30 天续签 Let's Encrypt 泛域名证书（`*.node.domain`），经 WebSocket 推送至节点内存热加载终结 TLS。
- **在线自更新与内置全平台下载仓**：Master 面板支持直连或 `ghfast.top` 加速源检测并更新至最新 GitHub Release，同时同步全平台二进制至内置 `/downloads/` 目录；在线节点可在面板内一键 OTA 升级。
- **Windows 原生系统托盘桌面端**：基于 Tauri v2，支持开机自启、单设备同时按隧道选择不同节点、热重载零断线与实时日志。

---

## 快速开始（3 分钟跑通）

### 1. 一键安装 Master 管理服务端（Linux）

在你的管理服务器上执行（国内服务器可直接加 `https://ghfast.top/` 前缀）：

```bash
# 直连 GitHub
curl -fsSL https://raw.githubusercontent.com/mohen-ink/MoFRP/master/scripts/install.sh | sudo bash -s -- master

# 或通过 ghfast 加速源下载脚本（脚本在拉取二进制时也会默认询问是否开启加速源）
curl -fsSL https://ghfast.top/https://raw.githubusercontent.com/mohen-ink/MoFRP/master/scripts/install.sh | sudo bash -s -- master --ghfast
```

安装完成后终端会自动打印：
- Web 管理面板地址：`http://<你的服务器IP>:7500`
- 首次启动自动生成的初始 `admin` 密码

> 如需开放给团队公网访问管理面板，推荐用 Nginx / Caddy 给 Master 的 `:7500` 套一层 HTTPS（需透传 WebSocket Upgrade 头）。

---

### 2. 一键添加并部署 FRP 节点（Linux）

1. 登录 Master Web 控制台，进入 **「节点」 → 「新增节点」**：
   - 填写节点名称、公网 IP/域名、FRP 绑定端口（默认 `7000`）、开放端口段（如 `10000-20000`）；
   - 如需 HTTP/HTTPS 域名穿透，填写泛解析根域名（如 `node1.example.com`），并在 DNS 服务商处添加一条泛解析记录：`*.node1.example.com → <节点公网IP>`。
2. 点击创建后，弹窗会直接生成一条 **Linux 一键安装命令**，复制到目标节点服务器运行即可：

```bash
curl -fsSL http://<Master地址>:7500/install-node.sh | sudo bash -s -- \
  --master http://<Master地址>:7500 \
  --node-id 1 \
  --secret <自动生成的节点密钥>
```

> 节点安装脚本会 **优先从你的 Master 内置 `/downloads/` 拉取对应架构二进制**（`amd64` / `arm64`），缺失时自动回退 GitHub Release，并配置 `systemd` 开机自启。

---

### 3. 面板开启泛域名自动 HTTPS（可选，免装 Nginx / Caddy）

如果你希望团队成员创建的 HTTP 隧道直接获得 `https://app.node1.example.com` 可信证书访问，且节点服务器不想折腾 Nginx：

1. 确保节点已配置泛解析根域名（如 `node1.example.com`），且 DNS 已将 `*.node1.example.com` 解析到节点 IP（Cloudflare 建议关闭小云朵 / 仅 DNS）。
2. 在 Master 控制台进入 **「证书管理」**：
   - 点击 **「添加 Cloudflare 凭证」**，填入拥有 `Zone:DNS:Edit` 权限的 Cloudflare API Token 和邮箱；
   - 在节点列表中点击 **「一键签发」**。
3. 约 15–45 秒签发完成后，Master 自动把证书通过 WebSocket 推送到节点内存并开启 **Auto-HTTPS**（到期前 30 天自动静默续签并热换证零断线）。

---

### 4. Windows 客户端使用

1. 前往 [GitHub Releases](https://github.com/mohen-ink/MoFRP/releases/latest) 下载 **`MoFRP-Setup-windows-amd64.exe`**（或从 Master 面板「系统与审计 → 内置下载仓」直接下载）。
2. 双击安装并启动 MoFRP 桌面端，输入：
   - **Master 地址**：如 `http://<MasterIP>:7500` 或 `https://frp.example.com`
   - **用户名 & 密码**
3. 登录成功后自动绑定设备并最小化到系统托盘；直接在桌面端或 Web 控制台新增/启停隧道（每条隧道可独立选择不同节点），改动实时内存热生效。

> Linux / 服务器端如需作为客户端使用，可直接下载对应架构的 `mofrp-client-linux-<arch>`：
> ```bash
> ./mofrp-client login --master http://<MasterIP>:7500 --username <用户名>
> ./mofrp-client run
> ```

---

### 5. 面板内一键更新 Master 与所有节点

1. 进入 Master 控制台 **「系统与审计」** 顶部的 **「版本更新与内置下载仓」** 卡片：
   - 按需开启或关闭 **GitHub 加速源**（默认 `https://ghfast.top/`，可自定义或切直连）；
   - 点击 **「更新 Master 并同步」**：Master 会拉取最新 Release 的全平台二进制（校验 `SHA256SUMS`）存入 `data/downloads/`，并原子替换自身由 `systemd` 秒级重启。
2. 进入 **「节点」** 页面，点击在线节点上的 **「一键更新」**：节点默认直接从 Master 内置 `/downloads/` 拉取对应架构二进制、校验 SHA-256 并自动重启上线。

> **按组件更新**：每个 Release 附带 `components.json`，标记本次实际变更的组件（master / node / client / desktop）。桌面端、Master 与节点页只在自身组件发生变化时提示更新，仅发布其他组件的版本不会被误报。升级 `VERSION` 后执行 `npm run sync-version`（`scripts/build.ps1` 会自动执行），CI 会校验版本文件与 `VERSION` 一致。

---

## 日常运维命令（Linux systemd）

```bash
# 查看状态与日志
sudo systemctl status mofrp-master
sudo journalctl -u mofrp-master -f

sudo systemctl status mofrp-node
sudo journalctl -u mofrp-node -f

# 卸载服务（保留 /opt/mofrp/data 数据目录）
sudo bash scripts/install.sh uninstall
```

---

## 本地开发与自行构建

前置依赖：Go 1.24+、Node.js 20+、Rust + MSVC 工具链（仅打包 Windows Tauri 客户端需要）。

```powershell
# 1. 运行全量 Go 单元与端到端测试
go test -v -count=1 ./...

# 2. 构建嵌入 Web 面板与全平台 Go 二进制（Windows + Linux amd64/arm64，CGO_ENABLED=0）
.\scripts\build.ps1 -SkipDesktop

# 3. 完整打包（包含 Windows Tauri v2 NSIS 安装包）
.\scripts\build.ps1
```

---

## 仓库结构

```text
mofrp/
├── cmd/
│   ├── master/          # 管理服务端入口（内嵌 React Web 面板）
│   ├── node/            # FRP 节点服务端入口（纯内存 frp/server + 内存 HTTPS 终结）
│   └── client/          # 跨平台客户端 / Tauri Sidecar（纯内存 frp/client）
├── internal/
│   ├── master/          # SQLite 存储、WS Hub、证书管理、在线更新、REST API
│   ├── node/            # 节点 Agent、内存 frps、Auto-HTTPS 反代、OTA 自更新
│   ├── client/          # 设备会话、多节点连接池、本地 IPC 服务
│   └── e2e/             # Master + Node + Client 全链路集成测试
├── packages/shared/     # 共享 TypeScript 类型、API SDK 与暖中性设计 Token
├── apps/
│   ├── web/             # React 19 + Tailwind v4 管理控制台
│   └── desktop/         # Tauri v2 Windows 原生系统托盘客户端
├── scripts/
│   ├── install.sh       # Linux 原生 systemd 一键部署脚本
│   └── build.ps1        # Windows 本地全平台构建脚本
└── .github/workflows/
    └── release.yml      # Tag 触发的全平台自动构建与 GitHub Release 发布流
```

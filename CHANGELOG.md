# Changelog

All notable changes to **MoFRP** will be documented in this file.

## [v0.1.8] - 2026-12-09

### 新增
- **管理员手动增加用户流量配额**：新增 `POST /api/users/:id/add-traffic` 接口并记录审计日志；「成员与配额」页面新增一键增加流量入口，支持 `+10 / +50 / +100 / +500 GB` 快捷档位与自定义 GB（含小数）并实时预览新配额。
- **管理员侧边栏按用户分组查看隧道**：管理员侧边栏「隧道」下新增可折叠的成员分组列表与隧道计数，支持一键切换查看「全部用户」或指定成员的隧道，新建隧道时也可直接指定归属用户。
- **管理员设备页展示归属用户**：设备列表预加载所属账号信息，管理员视图新增「所属用户」列与按用户筛选下拉框。

### 优化
- **普通用户节点页信息脱敏与精简**：后端对非管理员自动清空节点管理员备注、内部绑定端口、程序版本、系统架构、OTA 状态、全局代理/连接数与心跳时间（含 `/api/tunnels` 关联节点）；前端普通用户节点卡片仅展示节点名、状态、支持协议、开放端口段与泛域名等必要信息。
- **Windows 客户端静默覆盖升级**：桌面端触发更新时改用 NSIS `/S /UPDATE /R` 参数直接静默覆盖安装并自动重启，不再弹出“先卸载旧版再重装”向导；补充 `installMode: currentUser`、`allowDowngrades: true` 及 NSIS 预安装钩子自动清理残留 `mofrp-client.exe` 进程。

### 修复
- **节点与用户流量统计一直为 0B**：`mofrp-node` 内嵌运行 `frp/server` 时未开启 frp 自带 Dashboard，`frp` 未自动启用内存指标采集器；现于 `NewFrpsRunner` 中显式调用 `frpmetrics.EnableMem()` 恢复代理流量与连接数上报。

## [v0.1.7]

### 新增
- **桌面端沉浸式窗口与界面重绘**：改为无边框自绘标题栏，支持拖动、双击最大化、最小化/最大化/关闭到托盘，标题栏展示连接状态与版本；主界面重绘为状态面板、统计瓦片与隧道卡片布局，登录页改为分段式登录方式，日志抽屉支持本地清空，并统一圆角、悬停与状态动效。
- **按组件发布与更新提示**：每个 Release 附带 `components.json`，标记本次真实变更的 master / node / client / desktop；桌面端、Master 与节点页只在自身组件变化时提示更新，避免仅发布其他组件时被误报为有新版本。老 Release 无清单时自动回退到版本比较。
- **控制通道协议版本协商**：node/client 握手携带 `protocol_version`，Master 对版本不一致的组件记录警告并继续兼容运行，支持混版本滚动升级。

### 变更
- **版本单一来源**：`VERSION` 成为唯一版本源，新增 `scripts/sync-version.mjs` 同步 Tauri 与桌面端 manifest；CI 在打 tag 时校验一致性，发版流水线基于上一个 tag 自动生成并上传变更清单。

### 修复
- **桌面端安装包注册版本滞后**：`tauri.conf.json` 此前停留在 0.1.5，导致 v0.1.6 安装包在系统中显示旧版本；现由 `VERSION` 统一驱动并加入 CI 校验。

## [v0.1.6] - 2026-12-09

### 修复
- **升级 v0.1.5 后 Master 启动崩溃、systemd 反复重启并返回 502**：旧库中 `Node.VhostHTTPSPort` / `AutoHTTPS` 因 GORM 默认命名实际存于 `vhost_http_s_port` / `auto_http_s`；v0.1.5 固定列名后 AutoMigrate 试图向已有数据的 `nodes` 表新增无默认值的 `NOT NULL` 列 `vhost_https_port`，SQLite 报 `Cannot add a NOT NULL column with default value NULL`。现在启动时先把旧列原地改名（半迁移库则补齐数据后移除旧列）并为端口列补充默认值兜底，升级不再中断；新增回归测试覆盖完整旧库与半迁移两种状态。
- **自更新后页面自动刷新出现 502 Bad Gateway**：原先固定 4.5 秒刷新，新进程仍在校验/迁移/启动时会命中反向代理的 502。改为轮询 `GET /api/health`，服务真正就绪后再刷新（最长等待 60 秒后提示手动刷新）。
- **侧栏左下角用户区在长页面被挤出视口**：外层 `min-h-screen` 使侧栏被拉伸到整页高度，`justify-between` 把用户名/主题/改密/退出推到整页最底部；改为锁定视口高度、由主内容区独立滚动，任意页面下侧栏底部都固定在左下角。

## [v0.1.5] - 2026-12-09

### 新增
- **隧道端口/域名前缀实时校验**：新增 `GET /api/tunnels/check`，网页与桌面端在新建/修改隧道时，切换节点、协议、远程端口或域名前缀后自动校验可用性（端口范围与占用、前缀格式/保留词/冲突、节点是否开启对应端口与协议），显示完整访问地址与警告，校验不通过时禁用保存。
- **HTTPS 隧道 HTTP 自动重定向**：节点新增 HTTP 前置代理，访问 HTTPS 隧道域名的 `http://` 请求自动 301/308 重定向到 `https://`（含非 443 端口）。

### 变更
- **同一域名前缀仅允许出现一次**：同一节点上 HTTP 与 HTTPS 隧道共用前缀，后端创建/修改均强制唯一。
- **节点启用 Auto-HTTPS 后 HTTPS 隧道由节点终结 TLS**：本地普通 HTTP 服务可直接通过 `https://` 访问；未配置证书的节点会提示需本地服务自身支持 HTTPS（TLS 透传）。

### 修复
- **访问 HTTPS 隧道报 `ERR_SSL_PROTOCOL_ERROR`**：未配置证书时 TLS 透传到仅支持 HTTP 的本地服务导致握手失败，现已在校验阶段给出明确提示，并在配置证书后自动改由节点终结 TLS。
- **证书上传/签发后 `auto_https` 未写入**：`Node` 表 `vhost_https_port` / `auto_https` 列名被 GORM 自动转换为 `vhost_http_s_port` / `auto_http_s`，导致更新静默失败；现固定列名并自动迁移旧库数据，写入失败不再被忽略。
- 证书变更后改为按账户重新同步在线客户端的隧道配置。

## [v0.1.4] - 2026-12-09

### 新增
- **节点服务健康监控与异常告警**：`mofrp-node` 启动或热重载内嵌 `frps` 后立即上报 `frps_status`（`running`/`error`/`stopped`）与完整错误原因 `frps_error`；当节点控制面在线但 `frps` 启动异常时，面板徽标切换为红色「服务异常」并展示报错横幅，避免假在线误判。
- **服务器系统健康指标上报与展示**：`mofrp-node` 纯 Go 零依赖采集 Linux 主机 CPU 使用率与核数、内存占用、根分区 `/` 磁盘占用、1m/5m/15m Load、Uptime 及网卡实时出入速率，随 10 秒心跳上报 Master；管理员在节点页可直接查看可视化健康条与实时负载（对普通用户自动脱敏隐藏）。
- **节点实时运行日志在线查看**：`mofrp-node` 内置 500 行环形缓冲同步捕获节点自身及内嵌 `frps` 日志；Master 新增 `CallNodeRPC` 与管理员接口 `GET /api/nodes/:id/logs`，节点页新增日志弹窗支持手动刷新、3 秒自动刷新与一键复制。

### 修复
- **端口冲突导致 `7000` 端口僵尸监听泄漏**：`mofrp-node` 在调用 `frp/server.NewService` 前对 `BindPort` / `VhostHTTPPort` / `VhostHTTPSPort` 执行统一端口预检，避免如 `:80` 被占用时 `frps` 提前泄漏 `:7000` 监听导致客户端建连后无响应超时。

## [v0.1.3] - 2026-12-09

### 新增
- **客户端在线自更新（桌面端 + 无头 CLI）**：与 Master 一致直接对接 GitHub Releases（支持 API + 重定向回退、自定义 GitHub 加速源开关与地址、可选 `http/https/socks5/socks5h` 更新代理及 `SHA256SUMS` 完整性校验）。
  - **Windows 桌面客户端**：登录页与主界面右上角新增版本与更新入口，启动时后台静默检测新版本；弹窗内可配置加速源/代理、查看更新日志、实时展示下载进度，校验通过后自动关闭 sidecar 解除文件占用并启动新版 NSIS 安装程序。
  - **无头 CLI 客户端**：新增 `mofrp-client update`（支持 `--check`、`--tag`、`--mirror`、`--direct`、`--proxy`）和 `mofrp-client version` 子命令，支持 Linux 原子替换与 Windows 重命名旧 `.exe` 安全自更新。

### 修复
- **隧道状态一直显示「连接中」**：修复 `internal/client/pool.go` 查询 `frp v0.72` 代理状态时错误拼接 `userKey.` 前缀导致永远返回 `not found`（从而吞掉真实 `running` 状态与启动报错、并持续覆写 Master 状态）的问题。
- **节点断线重连复用已失效的一次性 `conn_token`**：为 `frp/client.Service` 注入自定义 `ConnectorCreator`，每次断线重连前自动向 Master 申请全新的一次性连接令牌并记录建连失败状态；同时缩短客户端状态上报周期至 2 秒并将隧道运行/异常切换记录到实时运行日志。

## [v0.1.2] - 2026-12-09

### 新增
- **账户一键启动码登录**：Master 账户列表支持为任意账号生成 Base64 编码的一键启动码（`mofrp1_...`，仅存储可轮换密钥哈希，不编码明文密码），支持复制启动码、复制无头 CLI 一键启动命令（`mofrp-client run --code <启动码>`）以及随时重新生成轮换使旧码失效。
- **桌面端默认一键启动码登录**：Windows 桌面客户端首页默认展示「一键启动码」登录入口，点击「更多登录方式」可切换为管理服务器地址 + 账号 + 密码登录。

### 变更
- **隧道改为账户范围（解耦客户端绑定）**：隧道归属账户而非绑定单台设备，网页控制台有可用节点即可直接创建与管理隧道；删除设备仅断开会话不再删除隧道；账号下在线客户端自动同步账户隧道并按账户零信任鉴权；升级老 SQLite 数据库时自动无损迁移移除旧版 `tunnels.client_id` 外键约束。

### 修复
- **节点一键 OTA 更新卡在 restarting**：修复 `mofrp-node` 退出时 `ReadJSON` 未响应上下文取消导致卡死 90 秒的问题；Master 在收到 `restarting` 后 1.2 秒主动关闭旧连接以兼容解救已部署旧版节点；前端节点页在 OTA 期间每 2.5 秒自动轮询刷新并防重入锁定按钮。
- **非 HTTPS 网页复制按钮失效**：新增兼容 HTTP IP 访问与移动端的 `copyText` 降级复制逻辑（`navigator.clipboard` → `execCommand('copy')` → 手动复制兜底），修复面板与桌面端全部复制按钮。
- **客户端重试/重登产生重复设备与版本号重复 `v`**：在客户端配置目录独立持久化本机 `device_id`，登录超时重试或退出重登均复用同一设备记录；修复设备列表版本号显示为 `vv0.1.1` 的问题。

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

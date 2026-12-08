# MoFRP

基于 Go 源码级嵌入最新版 `github.com/fatedier/frp`（`v0.72.0`）构建的完整内网穿透控制平面与客户端体系，纯内存运行，**磁盘零 `frpc.toml` / `frps.toml` 配置文件**。

## 架构组成

1. **`mofrp-master`（管理服务器）**
   - 单文件二进制（`go:embed` 内嵌 React 管理控制台），默认纯 Go SQLite 存储（免 CGO，支持直接交叉编译 Linux `amd64`/`arm64`）。
   - WebSocket + JSON 控制面，支持 30 秒一次性连接 Token、60 秒宽限期心跳互锁、服务端强校验端口/泛子域名、服务端限速与流量超额自动熔断。
   - 小团队开箱即用，后台支持切换注册策略（关闭 / 邀请码 / 开放）、成员配额与审计日志。
2. **`mofrp-node`（FRP 服务端节点）**
   - 单文件二进制，纯中心化从 Master 拉取节点配置并在内存中运行/热重载 `frp/server`。
   - 内置本地回环零信任 Plugin 桥接与 `pkg/metrics/mem` 内存流量增量采集。
3. **`mofrp-client`（跨平台客户端核心）& Windows Tauri v2 托盘桌面端**
   - 纯账号密码登录并绑定设备（本地仅存可吊销设备 Session，不存明文密码与隧道配置）。
   - 按隧道粒度并发管理多节点内存 `frp/client` 实例，支持 `UpdateAllConfigurer` 秒级热更新。
   - Windows 桌面端基于 Tauri v2（Rust 原生系统托盘、用户态开机自启免 UAC、托管 Go Sidecar）。

## 快速启动

### 1. 启动管理服务器 (`mofrp-master`)
```bash
./bin/mofrp-master.exe --listen :7500 --db ./data/mofrp.db
```
首次启动会自动生成管理员账号 `admin` 及随机初始密码（打印在控制台），浏览器访问 `http://127.0.0.1:7500`。

### 2. 接入节点 (`mofrp-node`)
在 Web 后台 **「节点 → 新增节点」** 中填好公网地址、开放端口段与泛解析域名，复制生成的启动命令执行：
```bash
./bin/mofrp-node --master http://127.0.0.1:7500 --node-id 1 --secret <NODE_SECRET>
```

### 3. 启动客户端
- **Windows 桌面托盘端**：运行 Tauri 构建的桌面程序（见 `scripts/build.ps1`），输入管理端地址和账号密码登录，直接在客户端管理本机隧道。
- **Linux / NAS / 服务器无头端**：
  ```bash
  ./mofrp-client login --master http://127.0.0.1:7500
  ./mofrp-client run
  ```

## 一键构建与交叉编译

```powershell
# 构建前端 + Windows/Linux (amd64/arm64) Go 三端 + Windows Tauri 桌面端
.\scripts\build.ps1

# 仅构建 Web 与 Go 三端（跳过 Tauri 安装包）
.\scripts\build.ps1 -SkipDesktop
```

# AGENTS.md

本文件面向在本仓库工作的自动化代理与维护者，只记录难以从代码直接推断、但改错会直接影响发版的约定。

## 版本与发布

- `VERSION` 是唯一版本来源（形如 `v0.1.7`），不要只改某个子项目的版本号。
- 修改版本后执行 `npm run sync-version`，它会同步：
  - `apps/desktop/src-tauri/tauri.conf.json`
  - `apps/desktop/package.json`
  - `scripts/build.ps1` 在打包前也会自动执行。
- CI 在打 tag 时执行 `node scripts/sync-version.mjs --check`；版本文件与 `VERSION` 不一致会直接失败。

发版步骤：

1. 更新 `VERSION` 与 `CHANGELOG.md`；`CHANGELOG.md` 必须有与 tag 对应的 `## [vX.Y.Z]` 段落，release workflow 会提取为 Release Notes。
2. 执行 `npm run sync-version`。
3. 提交 `chore(release): 发布 vX.Y.Z`。
4. 打 annotated tag 并推送：`git tag -a vX.Y.Z -m "vX.Y.Z" && git push origin master vX.Y.Z`。只有 `v*.*.*` 的 tag 会触发 `.github/workflows/release.yml`。

## 发布变更集（components.json）

每个 Release 附带 `components.json`：

```json
{"version":"v0.1.7","previous":"v0.1.6","components":{"master":true,"node":false,"client":false,"desktop":false}}
```

- CI 用 `git diff <上一个 tag>..HEAD` 调用 `scripts/changed-components.mjs` 生成，路径分类规则在脚本内：
  - `pkg/**`、`go.mod`、`go.sum` → 所有组件；
  - `cmd/master` / `internal/master` / `internal/store` / `apps/web` → master；
  - `cmd/node` / `internal/node` → node；
  - `cmd/client` / `internal/client` → client，同时 desktop（桌面端内置 client sidecar）；
  - `apps/desktop` → desktop；
  - `packages/shared`、根 `package.json` / `package-lock.json` → master + desktop。
- 更新判断必须读取该清单：只有自身组件变更才提示更新；清单缺失（老 Release）时回退到版本比较，绝不能默认“无需更新”。
- 桌面端仍全量构建。`release.yml` 里为 `build-desktop` 预留了按变更跳过的 `if`，但在所有部署都运行带清单感知的客户端之前不要启用：最新 Release 会缺 Windows 安装包，旧客户端会反复尝试下载不存在的资产。

## 协议版本

- `pkg/protocol` 的 `ProtocolVersion` 只在控制通道消息发生不兼容变更时递增。
- node/client 在 hello 中携带 `protocol_version`；Master 对不一致版本只记录警告并继续兼容运行，不要改成硬拒绝，除非同时提供迁移方案。

## 常用命令

- `npm run typecheck:web` / `npm run typecheck:desktop`
- `npm run build:web` / `npm run build:desktop`
- `go test ./...`
- `npm run test:release-tools`
- `npm run check-version`

## 提交约定

- 使用 Conventional Commits（`feat(scope): ...`、`fix(scope): ...`、`chore(release): ...`），描述用中文，与现有历史保持一致。
- 不要提交 `dist/`、`internal/master/api/webui_dist/*` 或本地构建产物。

# 开发与贡献

[首页](README.md) · [架构](docs/architecture.md) · [诊断规则](docs/diagnostics.md) · [路线图](docs/roadmap.md)

## 从源码运行

在仓库根目录使用 Go 1.26.4 或更新版本、Node.js、pnpm 和 Make。CI 使用 Node.js 24、pnpm 10。只运行发布版无需这些工具。

```bash
make build
./cc-insights rec --demo --detail
./cc-insights web --demo
```

`make build` 在 `web/` 安装依赖并构建前端，然后将 `cmd/insights/static/dist/` 嵌入 Go 二进制。已有本地开发软链接时，重新构建即可更新命令。`make clean` 会移除二进制、`release/` 和 `package/`。

Windows 原生 PowerShell 可分步构建。

```powershell
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go build -trimpath -tags=prod -o cc-insights.exe ./cmd/insights
.\cc-insights.exe rec --demo
```

## 开发网页

先运行 `make web-build`，确保 Go 嵌入目录存在。在两个终端中分别启动后端和 Vite。

```bash
go run ./cmd/insights web --demo --addr 127.0.0.1:8080
```

```bash
pnpm --dir web dev
```

Vite 把 `/api` 转发到 `localhost:8080`。检查最终页面和截取公开截图时，用 `make build` 后的二进制，避免开发服务器与嵌入页面的差异。

## 改动与验证

- 新渠道接入文件发现、解析、时间窗口和缓存复用路径。标明缺失字段的含义，使用合成样例覆盖异常和增量刷新。见[容错策略](docs/fallbacks.md)。
- 新诊断在 `cli_recommend.go` 里生成稳定的 ID、证据、解释和下一步操作。在 `rules/diagnostics.yml` 补充来源与阈值说明，同步 `rules/en.json`。覆盖阈值两侧和中英文输出。
- 修改统计口径时检查旧缓存能否复用，必要时升级 `CacheVersion`，记录迁移路径。修改 Web 字段时同步 `web/src/api/types.ts` 和 [API 文档](docs/api.md)。

在仓库根目录验证。首次检出时先构建静态资源。

```bash
make web-build
gofmt -l cmd/insights
go vet ./...
go test ./...
make test
make build
```

`gofmt -l` 应无输出。`make test` 启用 `prod` 标签。`make run-dev` 和 `make bench` 使用 `../data`，仅在有合适的测试数据时运行。

提交遵循 Conventional Commits，例如 `fix(parser): 修复跨日用量遗漏`。首次配置提交信息检查可运行 `pre-commit install --hook-type commit-msg`。PR 写明问题、修改和验证结果。涉及页面或输出时附演示截图或输出摘要，勿提交个人日志、缓存、密钥或真实会话。

## 更新截图

1. 使用目标版本运行 `cc-insights web --demo --addr 127.0.0.1:8932`。核对 `/api/version`、页面版本和「演示数据」标记。
2. 分别访问 `/dashboard?lang=zh`、`/dashboard?lang=en`。选择 Codex、30d、浅色主题，清空筛选，等待字体、趋势线和诊断加载。
3. 使用宽 1280 CSS 像素、设备像素比 2 的浏览器。截取页首到第一排完整诊断卡下方的留白，避开下一排。保留版本号、演示标记和数据原貌。
4. 更新 `docs/dashboard.png` 与 `docs/dashboard-en.png`。并排检查两版的裁切、语言、数字与示例是否一致。按 Ctrl+C 关闭演示服务。

## 发布检查

1. 同步 `web/package.json` 的版本号和 [CHANGELOG.md](CHANGELOG.md) 的版本标题。标签带 `v`，例如 `v0.2.1`，更新日志使用 `## [0.2.1] - 2026-12-30`。保留空的 `[Unreleased]`。发布工作流找不到对应章节时会失败。
2. 核对首页示例、链接、截图及安装脚本。可在干净的临时检出中用 `make release VERSION=vX.Y.Z` 预演。该目标先清理旧产物。核对压缩包内二进制的实际系统和架构、双语文档、图片和 `checksums.txt`。
3. 推送主分支后检查同一提交的 CI。五个平台分别为 Linux 和 macOS 的 amd64、arm64，以及 Windows amd64。临时构建可用 `gh run list --workflow ci.yml` 和 `gh run download <run-id>` 获取。
4. 经授权后给通过 CI 的提交打版本标签。推送 `v*` 标签会触发正式发布。检查 [Release 工作流](https://github.com/gqy20/cc-insights/actions/workflows/release.yml)、最新稳定版、下载文件及校验和。验证安装时将 `CC_INSIGHTS_BIN_DIR` 设为临时目录，避免覆盖本机命令。

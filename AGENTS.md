# 仓库指南

## 项目理念

cc-insights 是面向 Claude Code / Codex 的使用诊断工具，不只是统计或可视化工具。核心目标是把历史数据转化为可解释的证据、判断和改进方向，帮助人和 AI 看清失败、耗时、Token、Session、Bash 命令、工具调用、Plan 和 hook 信号背后的原因。

命令体系保持收敛。`rec` 负责诊断与建议，`err`、`why`、`cmd`、`tok`、`ses`、`net` 提供证据，`sum` 负责全局概览，`web` 负责本地可视化。新的分析能力优先增强 `rec`。

## 项目结构

主代码位于 `cmd/insights/`，使用单个 Go `main` 包。CLI 入口和报告构建在 `cli.go`、`cli_*.go`；Claude / Codex 解析、聚合、缓存和分析逻辑分布在 `parser.go`、`codex_parser.go`、`codex_hooks.go`、`aggregate*.go`、`cache*.go`、`*_analysis.go`。前端源码在 `web/`，构建产物在 `cmd/insights/static/dist/`；规则文件在 `cmd/insights/rules/`，其中 `bash.yml` 负责 Bash 分类，`diagnostics.yml` 负责诊断阈值说明；文档和截图在 `docs/`。

## 构建、测试与运行

- `make build`：构建静态 `cc-insights` 二进制文件。
- `make run`：构建并用默认数据目录运行。
- `make run-dev`：使用 `go run -tags=prod ./cmd/insights -data ../data` 开发运行。
- `make test`：使用 production tags 运行完整测试。
- `go test ./...`：开发时快速运行测试。
- `make clean`：清理二进制和发布目录。
- `make release`：构建多平台发布包。
- `cd web && pnpm dev`：前端开发（Vite 热更新，代理 `/api` 到 Go `:8080`）。
- `cd web && pnpm build`：前端类型检查并构建产物到 `cmd/insights/static/dist/`。

常用验证命令：`go run ./cmd/insights rec -p 7d -n 3`，`go run ./cmd/insights why -p 7d --reason timeout -n 5`。

## 代码风格

Go 文件提交前运行 `gofmt`。新增功能应放在对应领域文件中：CLI 报告放 `cli_*.go`，聚合放 `aggregate*.go`，缓存放 `cache*.go`，provider 解析放对应 parser，前端交互放 `web/src/`。命名使用清晰的动宾结构，例如 `buildCLISessionReport`、`cloneToolAnalysis`。CLI 命令保持三个字符左右且稳定。

## 测试要求

测试使用 Go 标准 `testing` 包，文件命名为 `*_test.go`，与实现文件同目录。新增 CLI 报告、解析逻辑、缓存路径、规则分类和诊断逻辑时，应补充聚焦测试。优先使用已有 fixture 和 helper，不依赖真实 `~/.claude` 或 `~/.codex` 数据目录。提交前至少运行 `go test ./...`；涉及 release、production tags 或前端静态资源时运行 `make test` / `make build`。

## 文档约定

- `README.md` 和 `README.en.md` 面向首次使用者。两版同步维护定位、截图、安装、演示、真实数据用法、隐私提示、命令速查和文档入口。以 150 行以内为目标，新增功能默认写入专题文档，只有影响首次使用或命令入口时才改首页。
- 每项细节只在一处完整说明。参数与筛选写入 `docs/cli.md`，渠道和 Token 口径写入 `docs/providers.md`，诊断与规则写入 `docs/diagnostics.md`，缓存恢复写入 `docs/cache.md`，日报协议和迁移写入 `docs/exports.md`，接口写入 `docs/api.md`。开发、截图、测试、发布流程归入 `CONTRIBUTING.md`，其他位置用相对链接引用。
- 公开示例与截图只用 `--demo` 合成数据。界面或示例变化时按贡献指南重新截取中英文版，保留演示标记，检查裁切和可读性。不要从真实会话截图后打码。
- 修改后对照 `-h` 和实现核对参数与默认值，运行两版演示命令，检查相对链接、锚点和图片。新增文档或移动资源时检查解压后的发布包，确保本地打包与 GitHub Release 都包含引用文件。
- `docs/roadmap.md` 只记录当前重点、后续方向和暂缓事项，不保留“已完成”清单。
- 已完成的功能、修复和行为变化及时写入 `CHANGELOG.md` 的 `[Unreleased]` 对应小节（新增 / 改进 / 修复 / 移除），发布时再归档到版本号下。

## 提交与 PR

提交信息遵循 [Conventional Commits](https://www.conventionalcommits.org)，格式 `<type>(<scope>): <subject>`，已由 `.pre-commit-config.yaml` 的 commit-msg 钩子强制校验（首次启用需 `pre-commit install --hook-type commit-msg`）。允许的 type：`feat`、`fix`、`docs`、`style`、`refactor`、`perf`、`test`、`build`、`ci`、`chore`、`revert`。每次提交聚焦一个清晰主题。PR 应说明问题、变更摘要、测试结果；涉及 Web 或输出格式时附截图或 CLI 输出摘要；有关联 issue 时一并链接。

## 安全与配置

不要提交真实 Claude Code / Codex 数据、缓存或日志。默认数据目录为 `~/.claude/`，Codex provider 默认读取 `~/.codex/`；本地缓存位于 `~/.cc-insights/cache/` 并按 provider 隔离。自定义 Bash 规则可放在 `~/.cc-insights/bash.yml`，内置默认规则位于 `cmd/insights/rules/bash.yml`；诊断规则说明位于 `cmd/insights/rules/diagnostics.yml`。

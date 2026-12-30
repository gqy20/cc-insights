<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/cc-insights-dark.svg" />
    <img src="docs/logo/cc-insights.svg" width="100" height="100" alt="cc-insights" />
  </picture>
</p>

<h1 align="center">cc-insights</h1>

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a></p>

<p align="center">面向 Claude Code / Codex 的使用诊断工具：把历史数据变成可解释的证据、判断和改进方向</p>

<p align="center">
  <a href="https://github.com/gqy20/cc-insights/actions/workflows/ci.yml"><img src="https://github.com/gqy20/cc-insights/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/gqy20/cc-insights/releases"><img src="https://img.shields.io/github/v/release/gqy20/cc-insights" alt="Release" /></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white" alt="Go" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-yellow.svg" alt="License: MIT" /></a>
</p>

cc-insights 是一个 code agent 使用诊断 CLI：默认读取 Claude Code 本地数据，也可通过 provider 读取 Codex、OpenCode、pi、ZCode、Qoder、DeepSeek Harness 等 agent 的本地日志。它把历史数据、项目会话、工具调用、失败样例、Token 消耗和 Session 生命周期整理成**可解释的证据、诊断结论和改进方向**。默认输出可读摘要，也提供本地 Web Dashboard，并支持时间范围筛选、缓存预聚合、并发解析和跨渠道命令失败率对比。

## 目录

- [为什么用 cc-insights](#为什么用-cc-insights)
- [快速开始](#快速开始)
- [命令速查](#命令速查)
- [与 AI 协作](#与-ai-协作)
- [配置与规则](#配置与规则)
- [Dashboard](#dashboard)
- [开发](#开发)
- [故障排查](#故障排查)
- [文档](#文档)

## 为什么用 cc-insights

cc-insights 的目标不是展示「用了多少 token、跑了多少命令」，而是回答**为什么 code agent 变慢、变贵或频繁失败**，以及**下一步该优化哪里**。

| 传统方式（翻 JSONL / 看终端日志） | 用 cc-insights |
|----------|-------------|
| 手动 grep `~/.claude` 找失败 | `cc-insights rec -p 7d` → 给根因候选、证据摘要和下钻命令 |
| 数不清 Token 花在哪 | `cc-insights tok -p 30d -j` → 按项目 / 模型 / 会话拆解 |
| Bash 命令频繁失败，如何看归因 | `cc-insights cmd -p 30d` → 按命令族 + 链式逐段 + 高风险命令 |
| 同一项目/模型下，哪个智能体命令失败更多 | `cc-insights cmd --compare -p 30d --project <项目片段> --model <模型片段>` → provider × 项目 × 模型 × 命令族分层对比 |
| 长会话失控难发现 | `cc-insights ses` → 找长会话 / 高失败会话 / Plan·Task 信号 |
| 想看可视化要自己搭 | `cc-insights web` → 单二进制本地起 Dashboard |
| 让 AI 帮分析但数据是乱的 | 所有命令 `-j` 输出结构化 JSON → AI 直接消费 |

用 `cc-insights cmd --provider codex -p 30d` 查看重复失败，或用 `cc-insights rec --provider codex -p 30d --id command.repeated_failure` 查看最频繁的一组。所选时间内，同一项目、会话、智能体和模型下，命令文本去除首尾空白后相同且确认失败至少 3 次就会列出。允许中间有成功或其他操作，首末失败间隔包含等待时间。复合命令按整条统计。新增字段 `repeated_failures` 只显示命令名和短指纹，不展示参数。

用 `cc-insights err --provider codex -p 30d` 查看 `by_nature`，用 `cc-insights why --provider codex -p 30d --nature invalid_glob` 筛选已保留的样例。网页「失败原因」支持切换到「按性质查看」。缓存自 4.38 起使用 SQLite 分块存储。

### AI 浏览器活动

`cc-insights net` 默认汇总 Codex、Claude Code 和 DSH 最近 30 天的工具事件。在网页顶部打开「AI 浏览器」，可以按渠道、日期、域名及项目查看趋势、导航结果、域名排行和近期记录。也可以直接访问 `/dashboard?view=browser`。

```powershell
cc-insights net -p all
cc-insights net --provider codex --domain github.com -n 20
cc-insights net --project demo --start 2026-12-01 --end 2026-12-07 -j
```

- 导航按明确的浏览器工具调用计数，包括新建页面、地址跳转、返回和刷新等尝试。工具报告成功不保证网页返回 HTTP 200。未知结果单列，点击、截图和读取快照等交互另计。
- 联网搜索、打开搜索结果、页内查找和直接抓取分开统计。脚本内的隐式跳转、重定向、后台资源请求和通用桌面操作不推断为导航。不会读取个人浏览器历史。
- 独立页面和重复导航只计算带 HTTP(S) 地址的导航。去掉账户、参数和片段后按地址指纹去重，域名筛选包含子域名。筛选会排除未记录网址的操作。
- 首次查询逐个扫描日志，在渠道缓存目录创建 `browser.db`，以后仅重读变化文件。索引保留日志文件位置、时间、项目目录名、工具、结果、域名和去重指纹，不保存完整目标网址、搜索词或正文。相同渠道内调用 ID 与时间戳均相同的分支记录合并。项目汇总按目录名忽略大小写。
- `-n` 限制展示记录数，优先展示最近导航，不影响总数。JSON 包含按日、项目、工具、渠道和域名分组的结果。

### 缓存升级与恢复

**v0.2.1 升级提示**　使用过开发版日报导出的用户，请先阅读[每日用量的时区与历史迁移](#每日用量的时区与历史迁移)。macOS 下载脚本请使用 `.tar.xz` 扩展名。完整变更见[更新日志](CHANGELOG.md)。

缓存 4.42 按设备本地自然日汇总。首次查询各渠道时会重新解析旧版缓存对应的日志，以后继续增量刷新。

从 4.40 起，Codex 同一会话中相邻的有效 `token_count` 若累计 Token 总数相同且大于零，只计一次请求和用量。累计值回落或缺失时，仍按单次用量统计。

从 4.39 之前的版本升级时，首次查询 DSH 会自动重建统计，首次查询浏览器活动会更新 DSH 索引。标记为 `isSeeded` 的子会话只统计自身新增的事件，继承的历史由父日志提供。如果父日志已删除，子会话中的历史副本也不会计入。

每个渠道的 `cache.db` 独立保存文件、日期、项目和会话统计。迁移旧版 Gob 缓存时会先写临时文件，提交成功后替换旧文件。迁移时需预留新旧两份缓存的磁盘空间。原始会话文件不会被改写。请避免新旧版程序同时写入同一目录。

常规时间查询读取摘要和所选日期的统计，按项目或会话筛选趋势时再读取匹配的分块。会话总数由索引跨日去重。增量刷新只重新解析变化或损坏的文件，重新聚合并发布日级统计。读取时发现日级数据块缺失或校验失败会尝试从文件统计恢复。SQLite 数据库本身损坏时，关闭正在使用该缓存的进程，备份对应渠道缓存目录后再移走该目录，下次查询会从原始日志重建。

Windows 默认按启动时可用物理内存的三分之一设置 Go 内存软目标，范围为 256 MiB 到 2 GiB。显式 `GOMEMLIMIT` 优先。每次构建按当时可用内存和 `GOMAXPROCS` 选择 1 到 4 个解析线程，无法读取可用内存时最多 2 个。软目标不限制进程峰值。

每次确认失败按错误信号推断一个性质。标签为 `shell_syntax`、`invalid_glob`、`invalid_argument`、`missing_dependency`、`environment`、`network`、`timeout`、`rate_limit`、`access`、`not_found`、`test_failure`、`lint_failure`、`expected_status` 和 `other`。状态轮询等可能属于预期行为，原始失败率仍保留。疑似失败不参与分类，重复失败在 `cmd` 中独立统计。长文本只检查首尾各 4 KiB，样例数量有上限，筛选结果可能少于汇总数。

复合命令整体失败且无法定位步骤时，工具层保留一次失败，涉及的每个不同命令各记一次未归因（`unattributed_count`），不计为该命令成功或失败。失败率仍按确认失败数除以调用数计算。独立执行 `rg` 或 `grep` 返回 1 且无输出时按无匹配处理。对于 `pwd; rg x`、`cd src && grep x file`、`ls | grep x` 等简单组合，只有能判断搜索决定退出码且未见错误信号时才按无匹配处理。测试或构建失败、显式设置 `pipefail`、重定向和无法判断的命令保留原始失败。

工具性能统计单列运行至少 60 秒的已识别常驻进程，如 `pnpm preview`、`npm run dev`、`python -m http.server` 和 `tsc --watch`。调用次数和失败状态保留，运行时长不参与普通工具的耗时总计、均值、极值与慢调用排名。`rec` 和网页展示单列结果，API 在 `tool_performance` 及各类别提供 `resident_count` 和 `resident_duration_ms`。命令用途不明确时仍计入普通耗时。

**核心设计原则：**

- **诊断优先** — `rec` 先给判断，再给证据和可执行下钻命令；不为每种解释继续堆命令
- **AI 友好** — JSON / Markdown / Table 三种输出，AI 直接解析继续分析
- **单文件部署** — 静态资源内嵌二进制，无外部服务依赖
- **规则可配置** — Bash 分类与诊断阈值用 YAML 配置，无需改代码
- **缓存加速** — 启动时构建 `~/.cc-insights/cache/`，API 优先读预聚合数据

## 快速开始

### 先用合成日志体验

从 v0.2.1 起，可以在没有真实日志的机器上运行以下命令。

```bash
cc-insights rec --demo --id command.repeated_failure --detail
cc-insights why --demo --reason exit_code_1
cc-insights cmd --demo --compare
cc-insights web --demo --lang en
```

示例中同一条 `go test ./...` 在 4 秒内失败 3 次。用 `why` 检查首次报错，再对照 `cmd` 和耗时诊断。演示模式在临时目录生成 Codex 和 Claude Code 日志，使用真实解析流程，不执行示例命令。分析默认使用 Codex，可指定 `--provider claude` 或 `--provider all`。不能同时指定真实数据、缓存或规则路径。显式指定的导出文件会保留，演示服务器按 Ctrl+C 退出时会清理临时目录。

默认使用中文，命令前后都可加 `--lang en` 切换英文。网页右上角可切换语言，保留当前视图和网址中的筛选条件。原始日志、用户输入与项目名保持原文。

### 1. 安装

**下载预编译二进制（推荐，无需 Go / Node 环境）**

从 [Releases](https://github.com/gqy20/cc-insights/releases) 下载对应平台包，解压后放到 `~/.local/bin`：

| 平台 | 文件 |
|------|------|
| macOS · Apple Silicon | `cc-insights_<ver>_darwin_arm64.tar.xz` |
| macOS · Intel | `cc-insights_<ver>_darwin_amd64.tar.xz` |
| Linux · amd64 | `cc-insights_<ver>_linux_amd64.tar.gz` |
| Linux · arm64 | `cc-insights_<ver>_linux_arm64.tar.gz` |
| Windows · amd64 | `cc-insights_<ver>_windows_amd64.zip` / `.exe` |

macOS / Linux 安装脚本按最新发布版的校验清单选择实际文件，兼容旧版 `.tar.gz` 与新版 `.tar.xz`。校验 SHA-256 成功后安装到 `~/.local/bin`，可用 `CC_INSIGHTS_BIN_DIR` 改目录。已有软链接会保留，源码用户继续用 `make build` 即可。

```bash
curl -fsSL https://raw.githubusercontent.com/gqy20/cc-insights/main/install.sh -o install-cc-insights.sh
less install-cc-insights.sh
sh install-cc-insights.sh
export PATH="$HOME/.local/bin:$PATH"
```

Windows 直接下载 `cc-insights_<ver>_windows_amd64.exe`，放到 `~/.local/bin`（或任意 PATH 目录）；也可下 `.zip`（含 README/LICENSE）。

**源码构建（需要 Go 1.26+，会自动构建前端）**

```bash
make build          # 先 pnpm 前端再 go build（static + strip），输出 ./cc-insights
```

Linux / Windows 本机装了 `upx` 时会额外压缩二进制；macOS 跳过 UPX（UPX 会剥离代码签名，压缩后的二进制无法运行）。

Windows 原生 PowerShell / cmd 也可直接用 Go 构建：

```powershell
go build -trimpath -tags=prod -o cc-insights.exe ./cmd/insights
```

### 2. 运行

```bash
cc-insights                # 默认输出最近 30 天 CLI 摘要
cc-insights web            # 启动 Web Dashboard（默认 :8932）
cc-insights web --addr :9090 --data /path/to/data
cc-insights rec -p 7d      # 诊断：根因 + 证据 + 下钻命令
```

### 3. 数据来源

默认读取 `~/.claude`（Claude Code 数据目录）。也可以通过 `--provider` 读取 Codex、OpenCode、pi、ZCode、Qoder、DSH；不带 `--provider` 的 `cmd --compare` 会默认比较全部可用渠道：

```bash
cc-insights sum --provider codex -p 24h
cc-insights rec --provider codex -p 7d
cc-insights cmd --compare -p 30d --project cc-insights --model claude-sonnet-4-5 -j
cc-insights web --provider codex
```

provider 说明：

| Provider | 默认数据目录 | 主数据源 | 说明 |
|----------|--------------|----------|------|
| `claude` | `~/.claude` | `projects/**/*.jsonl`、`debug/`、`tasks/` | 默认值，保留 Claude Code 的 hooks、tasks、skills 等完整诊断信号 |
| `codex` | `~/.codex` | `sessions/**/*.jsonl`、`logs_2.sqlite` | 支持 session、项目、模型 token、工具调用、命令、失败、Plan 步骤、hook trace 和 GPT/Codex 成本估算 |
| `opencode` | `~/.local/share/opencode` | `storage/message/*.json`、`storage/part/*.json` | opencode 会话与工具调用 |
| `pi` | `~/.pi` | `agent/sessions/**/*.jsonl` | pi agent 会话、工具调用与结构化失败 |
| `zcode` | `~/.zcode` | `cli/db/db.sqlite`（只读） | ZCode 等本地 agent：message/part/model_usage 三表给出消息、项目、模型 token、请求时长吞吐、工具调用、Bash 命令族与结构化失败 |
| `qoder` | `~/.qoder` | `projects/**/*.jsonl`（Claude 兼容 schema）、AppData 下 `main.sqlite`（只读增强）、`logs/runs/*/qodercli.log` | Qoder 会话/工具/失败/任务/技能诊断。官方不下发 token（实测恒为 0），消耗按 `credits` 计，另按 `context_usage_ratio`×模型窗口给出**估算输入 token**（`~` 前缀，仅输入侧）；上下文压力用 `context_usage_ratio` 峰值；状态库另补 turn 级 failed/interrupted 结局与整轮耗时；模型别名的真实名称与窗口从运行日志解析，仅在展示层套用 |
| `dsh` | `~/.dsh` | `sessions/**/session.v4.jsonl.zstd` | DeepSeek Harness 会话、子代理归并、工具调用、结构化失败与 token/cacheRead 用量；原始 usage 无缓存写字段，`pwsh` / `powershell` 归一为 Bash 命令 |
| `all` | 各渠道默认目录 | 上述全部合并 | 跨渠道合并视图，不落盘 |
| `auto` | 按 `--data` 目录检测 | 按目录特征识别 | 适合显式传入数据目录时自动识别 |

缓存统计口径：

| Provider | 缓存读来源 | 缓存写来源 | `input` 是否含缓存读 |
|----------|------------|------------|----------------------|
| `claude` | `cache_read_input_tokens` | `cache_creation_input_tokens`（含 5m/1h 分档） | 否 |
| `codex` | `cached_input_tokens` | 无 | 是 |
| `opencode` | `tokens.cache.read` | `tokens.cache.write` | 否 |
| `pi` | `usage.cacheRead` | `usage.cacheWrite` | 否 |
| `zcode` | `tokens.cache.read` | `tokens.cache.write` | 是 |
| `qoder` | 字段存在但恒为 0 | 字段存在但恒为 0 | — |
| `dsh` | `usage.cacheReadTokens` | 无 | 否 |

`缓存读占比 = 缓存读 / (未缓存输入 + 缓存读 + 缓存写)`，因此不同 provider 的
`tok`/Web 成本卡可直接横向比较。模型名带渠道前缀（如 `minimax-cn/MiniMax-M2.7`）
定价匹配时会回退到裸模型名。

可用 `--data` 指定任意目录：

```
~/.claude/
├── history.jsonl        # 命令历史
├── stats-cache.json     # 统计缓存
├── projects/            # Claude Code 项目会话 JSONL
├── tasks/               # Task 数据
└── debug/               # runtime 事件日志目录
```

Codex 数据目录示例：

```
~/.codex/
├── history.jsonl
├── session_index.jsonl
├── logs_2.sqlite        # Codex runtime / hook trace 日志
├── state_5.sqlite       # Codex 本地状态（当前仅作能力核对，不作为主分析来源）
└── sessions/            # Codex session JSONL，按 YYYY/MM/DD 分层
```

## 命令速查

| 命令 | 作用 | 示例 |
|------|------|------|
| `sum` | 全局概览 | `cc-insights sum -p 7d` |
| `rec` | 诊断结论、证据、触发条件、根因候选、建议动作、下钻命令 | `cc-insights rec -p 7d` / `rec --detail` / `rec --prompts` |
| `why` | 按原因 / 工具 / 模型 / 项目 / Session 下钻失败样例 | `cc-insights why -p 7d --reason timeout -n 5` |
| `cmd` | Bash 命令族、具体命令、高风险命令（含链式 `&&`/`;` 逐段解析）；`--compare` 跨渠道分层对比 | `cc-insights cmd -p 30d -j` / `cmd --compare -p 30d --project <项目> --model <模型>` |
| `tok` | Token、模型、项目和会话消耗 | `cc-insights tok -p 30d -j` |
| `ses` | Session 生命周期、长会话、高失败会话、Plan/Task 信号 | `cc-insights ses -p 7d -n 5` |
| `err` | 失败来源：失败原因、失败工具和模型组合 | `cc-insights err -p 7d -j` |
| `web` | 启动 Web Dashboard | `cc-insights web --addr :8932` |

`rec` 是主诊断入口，其余命令是稳定的原始证据下钻。新增分析能力优先进入 `rec` 的解释层，而非新增命令。

**全局 flags：**

| Flag | 说明 |
|------|------|
| `-p, --preset` | 时间范围：`24h`、`7d`、`30d`、`90d`、`all` |
| `--start / --end` | 自定义日期范围（`YYYY-MM-DD`） |
| `-f, --format` | 输出格式：`table`、`json`、`markdown` |
| `-j` / `-m` | 输出 JSON / 输出 Markdown |
| `-n` / `--limit` | Top N 数量（`why` 表示样例数） |
| `--detail` | 展开 `rec` 的触发条件、根因候选和优化目标 |
| `--id <id>` | 按诊断 ID 精确过滤 `rec` 输出 |
| `--prompts` | 在 `rec` 中分析用户提示词画像、协作偏好和候选规则 |
| `--reason / --category / --tool / --model / --project / --session` | 多维过滤 |
| `--data <path>` | 数据目录（默认 `~/.claude`） |
| `--provider <name>` | 数据源：`claude`、`codex`、`opencode`、`pi`、`zcode`、`qoder`、`dsh`、`all`、`auto`（默认 `claude`） |
| `--cache <path>` | 缓存目录（默认 `~/.cc-insights/cache`；内部按 provider 隔离，例如 `claude/cache.db`、`codex/cache.db`） |
| `--rules <path>` | Bash 分类规则（默认内置 `rules/bash.yml`，也读 `~/.cc-insights/bash.yml`） |

### 每日用量的时区与历史迁移

`sum --daily` v2 按**运行设备本地自然日**统计。日志中的 UTC、带偏移的 RFC3339 和 Unix 毫秒先按同一时刻换算到本地，再生成日期、小时和诊断缓存。`date` 与 `hourly[0..23]` 使用当地日历，`tz` 是该日开始时的 UTC 偏移。夏令时切换日重复的小时合计，跳过的小时为零，不能把 `tz` 当作全天每个事件的固定偏移。`exported_at` 是导出时刻，合并时按实际时刻比较。`day_zone` 是缓存 4.42 起的分日口径标记，供识别旧数据与时区切换，不是 IANA 时区名。

`messages` 与 `hourly` 统计模型回复。工具按调用时刻、Token 按渠道用量事件记账，跨日时可出现零回复但有工具或消耗的行。`rec --prompts --prompt-stats` 固定按北京时间统计本人提问，二者数量独立。跨设备需要北京时间日报时，请确保源进程本地时区也是北京时间。其他时区已汇总的行无法仅凭小时消息数精确换算 Token、工具和会话。

**从 4.41 及更早的缓存迁移**

1. 先保留现有日报和历史来源。旧版可能把 UTC 日期标成当地偏移，不能根据旧 `tz` 判定已校正。切换到新版后，旧版或不同时区的缓存会触发重建，文件级和增量统计也会重算。可在新的空目录使用独立 `--cache` 和新的 `--out` 先核验，沿用原设备别名。

   ```powershell
   cc-insights sum --daily --provider all --device demo --cache .\verify-cache --out .\verify-daily.jsonl
   ```

2. 核对 stderr 中跳过的渠道，按设备、渠道检查日志覆盖区间及跨日前后消息、Token、工具总量。旧版遗漏过仅有消耗的日期，总量差异需逐项核实。`--out -` 输出当前快照，管道消费方也应检查 `day_zone`。
3. 同设备同渠道分日标记不同（包括旧行无标记）时，默认文件合并报错并保留原文件。旧日期可能完全移到次日，按 `(device, provider, date)` 覆盖会留下旧键并重复计数。确认日志完整后，整体替换该设备该渠道的旧分区，并同步清理下游不再存在的旧键，避免新旧两份同时求和。
4. 日志缺失时保留旧分区单独归档，先核对交界日期，无法还原的区间标为旧口径或未知。不要在唯一历史文件上使用 `--rewrite`，它会清除本次未导出的其他设备、渠道和日期。定时任务切换前先完成迁移。

### 每日提问摘要与源机追溯

在每台设备上给它指定一个稳定、非敏感且唯一的别名。开发目录可把以下命令中的 `cc-insights` 换为 `go run ./cmd/insights`。

```powershell
cc-insights rec --prompts --provider all --prompt-stats --device demo --start 2026-01-01 --end 2026-01-02
```

stdout 只输出一个 JSON 对象。以下为单渠道合成例。

```json
{"v":1,"device":"demo","generated_at":"2026-01-03T00:00:00Z","tz":"+08:00","channels":{"claude":"ok"},"rows":[{"device":"demo","provider":"claude","date":"2026-01-02","raw_messages":6,"prompts":5,"characters":15,"kinds":{"followup":3,"task":2},"hourly":[5,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]}]}
```

- `v` 是摘要协议版本，`generated_at` 为 UTC 采集开始时间。按 `(device, provider, date)` 替换同键数据，重复采集不要相加。`date` 固定为北京时间 UTC+08:00，起止日期均含。默认全历史，摘要的 `--preset 24h/7d/30d/90d` 分别覆盖含今天的 1/7/30/90 个北京时间自然日。自动同步建议显式传两个日期。`--data` 需指定单个渠道。
- 先检查 `channels`。`ok` 表示完成扫描，该范围内无行的日期表示未读到消息。`missing` 表示找不到日志文件或数据库，`error` 表示检测到读取、解析或过滤错误。两者均不出行，保留原有数据并提示缺口。部分成功退出 0，全渠道不可用仍输出状态并非零退出。参数错误非零退出，诊断走 stderr。不要把 stderr 并入管道。若使用了会话或项目筛选，结果仅供局部核对，勿覆盖完整日报。
- `raw_messages` 是既有人类消息导出在该北京时间日的条数，含重复及已标记的子线程、外部来源。`prompts` 仅保留手工或来源为空的消息，排除子线程、`:sub`、空白，按渠道、会话、导出时间（秒）、清理及脱敏后去首尾空白的文本去重。`characters` 按 Unicode 码点计数。`kinds` 按类型计数，`hourly` 依次为 0–23 时，两者各自合计等于 `prompts`。用量和消息量仍走 `sum --daily` v2，原 `rec --prompts --daily` 仍按本机日期展示未去重条数。
- 摘要只含计数、固定元数据、指定的设备别名和可选主题名。过滤配置、日志留存和版本都会影响结果。扫描无法识别已删除的部分历史。为保留跨日类型与追问关系，指定一天也要扫描历史。

在来源设备执行下列命令。使用相同日志、过滤配置和主题文件。明细包含敏感内容，请仅在本机查看。

```powershell
$bucket = @('rec','--prompts','--provider','claude','--prompt-details','--start','2026-01-02','--end','2026-01-02')
$rows = @(cc-insights @bucket | ForEach-Object { $_ | ConvertFrom-Json })
$rows.Count
cc-insights @bucket --kind task --context
$sid = $rows[0].session
if ($sid) {
  cc-insights @bucket --session $sid --context
  cc-insights ses --provider claude --preset all --session $sid -j
  cc-insights why --provider claude --preset all --session $sid -j
  cc-insights rec --prompts --provider claude --preset all --session $sid --export -
}
```

明细为 JSONL，包含北京时间、会话、项目、类型和脱敏文本。`--context` 增加上一条助手回复末尾（最多 600 字符）。Codex 优先使用 `id`，其次 `session_id`，都缺失时与会话分析一样使用日志路径。`ses` 查看会话，`why` 只查失败证据。两者依赖分析缓存，缓存未更新或日志仅有提问、暂无助手回复时可能没有命中。显式空白 `--session` 会报错，避免意外查到所有会话。原始 `--export -` 与 `--daily` 支持 `--session` 精确匹配和 `--project` 忽略大小写的路径片段匹配，两项取交集，未命中为空。合成例中 A 4 条、B 2 条，A 有同秒同文重复 1 条，明细为 A 3 条、B 2 条，其中 `--kind task` 共 2 条。

可选地给摘要和明细都加 `--topic-rules topics.json`，文件内容例如 `[{"name":"build","pattern":"compile|build"},{"name":"test","pattern":"unit test"}]`。名称和设备别名限 1–64 个字母、数字、下划线或短横线。每条只分配一个主主题。取最后一个 `## My request:` 之后的内容，否则截去引用聊天、环境或批注段。从前 6000 个码点按 Go 正则忽略大小写匹配，按不同完整匹配串数量选最高分，同分取文件顺序，未匹配为 `other`。不支持 Python 特有的前后断言和捕获组计分。

同会话内未匹配的 `followup/continue/approval` 若不超过 32 个码点，且距最近直接命中大于 0、至多 30 分钟，则沿用其主题。推断不刷新时间，其他未分类消息清除锚点。`topics` 是总分布，`inferred` 是其中推断出的子集，空分布省略。明细可加 `--topic build` 或 `--inferred-only`。业务词库和原文匹配由调用方维护。

## 与 AI 协作

cc-insights 本身就是为 AI 协作设计的诊断工具。所有命令支持 `-j` / `--format json`，输出结构化数据供 Claude Code、Codex 等 AI 直接解析和继续推理：

```bash
cc-insights err -p 7d -j
cc-insights why -p 7d --reason timeout -n 20 -j
cc-insights tok -p 30d -j
cc-insights cmd -p 30d -j
cc-insights cmd --compare -p 30d --project cc-insights --model claude-sonnet-4-5 -j
cc-insights ses -p 30d -j
cc-insights rec -p 30d -j
cc-insights rec -p 30d --id performance.slowest_call -j
```

> **典型协作流**：先让 AI 跑 `rec -p 7d -j` 拿到诊断结论与根因候选 → 对感兴趣的 ID 跑 `rec --id <id> -j` 或对应下钻命令（`why` / `cmd` / `tok` / `ses`）取原始证据 → AI 基于证据给出优化 `CLAUDE.md` / hooks / MCP 配置或封装工具的建议。

## 配置与规则

| 文件 | 作用 |
|------|------|
| `cmd/insights/rules/bash.yml` | Bash 命令分类规则（模式匹配、风险等级标记、链式命令分段） |
| `cmd/insights/rules/diagnostics.yml` | `rec` 诊断规则：指标定义、阈值、数据来源、触发解释 |

两者均可直接修改后热重载，无需重新编译。`--rules` 可加载自定义 Bash 规则，也会自动读取 `~/.cc-insights/bash.yml`。

## Dashboard

`cc-insights web` 启动本地 Dashboard，一个全局筛选状态驱动整屏分析，支持暗色模式和 Claude Code / Codex / OpenCode / pi / ZCode / Qoder / DSH provider 切换；首行导航可进入独立「跨渠道对比」页，按项目、模型和命令族比较各智能体的确认失败率。

<img src="docs/dashboard.png?v=0.2.0-dashboard-20260704" alt="cc-insights Dashboard：Claude Code provider 总览、诊断建议与证据下钻" />

**能力一览：**

- 每日活动 / 会话趋势（折线）、项目活跃度排名、星期与工作时段分布（柱状）
- Slash Commands 使用、模型使用分析（含 Token）
- 诊断建议卡（severity + 证据 + 动作）与证据下钻面板（失败 / 命令 / Token / Session / 工具 5 个 tab）
- 跨渠道提示词数量面板：按天统计各渠道真人输入，区分主会话与子代理，支持时间/项目过滤和手动刷新
- 跨渠道命令失败率对比页：provider × 项目 × 模型 × 命令族，含 Wilson 95% CI、missing 与 low_sample 标记
- 时间范围快捷预设 + 自定义；模型 / 工具 / 原因 / 项目 / Session 多维联动
- Provider-aware 运行时面板：Claude Code 展示 hooks / skills / task 文件信号；Codex 展示 hook trace 与 `update_plan` 步骤，并隐藏没有可靠数据来源的 Skill / Agent 空卡片

打开浏览器访问：

- Dashboard: http://localhost:8932/dashboard
- API: http://localhost:8932/api/data?preset=7d

接口参数、响应结构和可信度（`coverage`）约定见 [API 文档](docs/api.md)。

## 开发

```bash
make run-dev        # 开发模式运行（使用 ../data）
make test           # production tags 下运行测试（自包含 fixture）
go test ./...       # 开发时快速测试
make bench          # 性能测试
make release        # 多平台发布包（Linux/macOS/Windows）
```

前端源码在 `web/`（React + TypeScript + Vite + Tailwind + Recharts + TanStack Query），改 UI 后 `pnpm build` 产物落到 `cmd/insights/static/dist/` 经 `go:embed` 内联。详见 [前端重构计划](docs/plan/frontend-react-refactor.md)。

性能参考：72 核机器、约 2.2G 数据，全量解析约 5 秒，`history.jsonl` 解析约 0.05 秒。

## 故障排查

**Dashboard 无法启动**

```bash
ls -la ~/.claude/history.jsonl     # 确认数据目录存在
lsof -i :8932                      # 确认端口未被占用
cc-insights --data ~/.claude 2>&1 | tee debug.log
```

**图表不显示 / 数据加载慢**

1. F12 打开开发者工具，检查 Console 与 Network 是否有请求失败。
2. 运行 `make bench` 看并发解析耗时；`sysctl -n hw.ncpu`（macOS）/ `nproc`（Linux）查看可用核心数。

## 发布

发布前将 `CHANGELOG.md` 的未发布内容移到对应版本标题下（例如 `## [0.2.1] - 2026-12-30`），保留空的 `[Unreleased]`，并同步 `web/package.json` 的版本号。Go 二进制的发布版本由 Git 标签注入。推送 `v0.2.1` 这样的标签后，GitHub Actions 会提取不带 `v` 的同名章节作为发布说明，缺少该章节会导致发布失败。

发布包覆盖以下五种平台组合。

- Linux: `amd64`、`arm64`
- macOS: Intel (`amd64`)、Apple Silicon (`arm64`)
- Windows: `amd64`

本地 `make release` 也能生成同样的包（依赖 Unix shell 工具，Windows 建议用 Git Bash / WSL）。普通用户直接下载 [Release 产物](https://github.com/gqy20/cc-insights/releases)即可。

### 获取 CI 构建产物

每次推送到 main 或提交 PR 都会触发 CI 构建 5 平台二进制（linux/darwin × amd64/arm64 + windows/amd64）。产物是 GitHub Actions artifact，可用 gh CLI 直接下载：

```bash
gh run list --limit 3                               # 查看最近的 CI run
gh run download <run-id>                            # 下载该次 run 的全部平台产物
gh run download <run-id> -n cc-insights-linux-amd64 # 只下载某个平台
```

artifact 临时保留 90 天；正式发布版见 [Releases](https://github.com/gqy20/cc-insights/releases)。

## 文档

- [Web Dashboard API](docs/api.md) — 接口、参数、响应、可信度约定
- [架构说明](docs/architecture.md)
- [诊断体系](docs/diagnostics.md)
- [容错与降级策略](docs/fallbacks.md)
- [路线图](docs/roadmap.md)
- [Codex 数据源调研](docs/archive/codex.md)

## License

[MIT](LICENSE)

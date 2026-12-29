# 更新日志

这个文件记录项目中值得关注的版本变化。

项目使用带 `v` 前缀的语义化版本标签，例如 `v0.1.0`。

格式基于 [Keep a Changelog](https://keepachangelog.com/zh-CN/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### 日报与时区

- 修复 Claude、Codex、Pi、Qoder 和 DSH 的 UTC 日期与本地小时错位。补齐跨午夜仅有用量或工具调用的日期，按历史日期计算 `tz`，按实际导出时间合并。
- 缓存升至 4.42。`sum --daily` v2 增加 `day_zone`，拒绝在同一设备和渠道混写不同分日口径。升级请先用 `--out` 导出新文件，按 README 核对历史覆盖后切换。

### 提问统计与追溯

- `rec --prompts --prompt-stats` 按设备、渠道和北京时间自然日输出脱敏摘要及采集状态。`--prompt-details` 在源机复查同口径去重明细，支持可选主题、类型和上下文。
- 修复 `rec --prompts --export` 和 `--daily` 忽略会话与项目筛选的问题。Codex 提问明细与会话分析使用相同的会话标识回退顺序。

### 浏览器活动

- 增加 `net`、`/api/browser` 和「AI 浏览器」页。单独统计 Codex、Claude Code 和 DSH 的显式导航、交互、搜索、联网打开、页内查找与抓取。按文件复用本地索引，支持项目、域名和日期筛选。

### 改进

- 缓存 4.38 使用 SQLite 事务保存渠道内的文件、日期、项目和会话分块。增量刷新复用 4.37 文件统计，检测文件删除，校验并修复损坏的数据块。按时间范围加载查询数据，Windows 按可用物理内存调整解析并发和 Go 内存软目标。
- 增量刷新复用锁前后未变化的主缓存，提前跳过已过期的诊断快照，逐日合并已有统计。Codex 常见响应记录只解码一次，超大日志行的缓冲区及时释放。构建日志增加各阶段耗时与 Go 堆内存采样，保留 4.37 缓存兼容性。
- 重建缓存最多同时解析 4 个文件并按顺序合并，缩短长文本预览的内存占用时间，复用已加载或刚构建的缓存。默认 Go 内存软目标为 2 GiB，可通过 `GOMEMLIMIT` 覆盖。兼容现有 4.37 缓存。

### 新增

- `err` 和网页失败原因图增加确认失败性质汇总，`why --nature` 可按性质筛选样例。保留渠道原因和原有失败率，缓存升级至 4.37。

- `cmd` 显示同一会话中重复失败的命令、指纹、次数、首末间隔和智能体，`rec` 增加 `command.repeated_failure` 诊断。缓存版本 4.36，首次查询需重建。
- **跨渠道命令失败率分层对比**：新增 `cmd --compare`、`/api/command-compare` 与 Web「跨渠道对比」页，按 `provider × 项目 × 模型 × 命令族` 聚合确认失败率，单列 missing，提供 Wilson 95% CI 与 `low_sample`（调用数 < 20）标记；模型名去除 `provider/` 前缀并统一大小写，项目路径统一分隔符、盘符大小写与 WSL `/mnt/<drive>/` 前缀。
- **Provider 口径矩阵与缺失字段展示**：新增 `ProviderCapabilities`，标注各渠道确认失败信号来源与缓存读/写字段可用性；`tok` CLI、`/api/data`、跨渠道对比接口与 Web 成本/缓存图均展示口径提示，源数据未提供缓存写字段时显示 `—` 而不是 0。
- **跨渠道命令分层缓存**：provider cache 新增按日期预聚合的 `CommandStrata`；跨渠道对比优先读取分层缓存，只在任一 provider 缓存缺分层时回退日快照聚合，减少切换时间范围时的重复扫描。
- **Provider cache 预热与 stale-while-revalidate**：Web 启动后后台预热跨渠道对比会用到的渠道缓存；provider 内存缓存缺失但磁盘缓存结构可用时，先返回旧缓存并后台强制刷新，避免活跃大会话解析阻塞首个请求。
- **命令工具名跨渠道归一**：新增 `canonicalToolName`，将 `bash`、`exec_command`、`shell`、`pwsh`、`powershell`、`cmd` 等命令类工具统一识别为 `Bash`；`why --tool Bash`、Web 工具过滤、失败分类和 `cmd` 诊断样例匹配都会命中规范化后的命令工具。DSH 的 `pwsh` 调用现纳入 Bash 命令统计。
- **跨渠道提示词数量统计**：新增 `/api/prompt-compare` 与 Web「跨渠道对比」页的提示词面板，按天展示各渠道真人输入数量，区分主会话与 `:sub` 子代理，复用时间/项目过滤；结果使用 10 分钟内存缓存。面板改为手动点击“加载”，首次全渠道原始日志扫描不再自动阻塞跨渠道页面。
- **跨渠道命令对比结果缓存**：`/api/command-compare` 增加 5 分钟进程内报告缓存，并用 provider cache 指针/版本/规则哈希/构建时间生成指纹；provider 缓存重载、筛选变化或 `force=1` 会重新聚合。实测热态第二次相同请求从约 2.5s 降至约 25ms，强制刷新仍约 2.4s。
- **Web 独立页面与首行导航**：总览与「跨渠道对比」拆为独立页面，首行提供导航切换；视图与时间/项目/模型筛选写入 URL query（`view`、`preset`、`project`、`model` 等），切换视图保留筛选；对比页提供项目/模型输入过滤、命令族下拉与「仅可对比分层」视图。
- **多 provider 接入与新版格式解析补齐**：新增 OpenCode、pi、ZCode、DeepSeek Harness（DSH）等渠道解析，补齐 Codex `.jsonl.zst` / archived sessions / compacted / item_completed / fork 标记、OpenCode SQLite 与 message error、DSH 子代理归并与轮次结局、Claude API 错误记录与 api-request-blob、pi/ZCode/Qoder 新版字段。
- **Qoder provider 支持**：新增 `--provider qoder`（默认数据目录 `~/.qoder`）。Qoder 的 transcript 是 Claude 兼容 schema，会话、项目、工具调用、结构化失败、任务与技能诊断开箱可用；子代理 transcript 位于 `projects/<slug>/<session>/subagents/agent-*.jsonl`，其可读名字（`Explore` / `general-purpose`）从同级 `.meta.json` 的 `agentType` 补全。Qoder 官方**不下发 token**（实测 transcript 与运行日志的 `input_tokens`/`output_tokens` 恒为 0），因此消耗改用 `credits` 口径展示，上下文压力改用 `usage.context_usage_ratio` 峰值；AppData 下的 `main.sqlite` 作为只读增强层，补充 turn 级 `failed`/`interrupted` 结局与整轮耗时。Linux 平台的状态库路径尚未核实，探测不到时整层静默跳过。
- **Qoder 模型别名还原真实名称**：transcript 的 `message.model` 是内部别名（`qfmodel`、`smodel`、`qmodel_38max`、`dfmodel`），真名只出现在 `logs/runs/*/qodercli.log`。现在从 `model_config={"key":..,"display_name":..}` 与 `[Routing] Validated model 'x' (Y) from catalog` 两类行解析别名→真名（实测 5 个别名全部命中），`tok`/`sum` 表格、Markdown、JSON 的 `model_name` 字段与 Web 图表、模型筛选下拉同步展示。真名只在渲染边缘套用，聚合 key 与缓存仍是别名——日志随时可能被清掉，用真名聚合会让同一模型在缓存里裂成两个桶；查不到就退回别名，统计口径不变。扫描仅在 provider 为 `qoder`/`all` 时发生（实测 73MB 日志 0.15s，Claude 路径零成本），并按 run 目录从新到旧设字节预算，超预算的日志跳过。
- **Qoder 估算输入 token**：官方不下发 token，但每条 assistant 记录带 `usage.context_usage_ratio`（该次请求的上下文占用比例），而各模型的输入窗口（`max_input_tokens`）在运行日志的 `model_config` 行与状态库 `chat_model_preferences.context_window` 都有（日志是请求时实际配置、优先；状态库兜底，实测前者 qfmodel=180k/dfmodel=1M，后者清一色 400k 更像 UI 默认）。`tok` 现按"该模型 Σratio×窗口"给出估算输入（`~` 前缀 + 洞察注明口径），输出侧无任何锚点、不做估算。解析层只累加 `context_ratio_sum` 这一原料，乘法在渲染层完成，窗口变化或日志缺失都不会污染缓存统计（CacheVersion 4.24）。

### 修复

- 工具耗时单列运行至少 60 秒的已识别开发服务器、预览服务和监听进程，保留调用与失败统计。`rec` 将 `ask_user_question` 归入交互等待。修复简单复合命令末尾 `rg`、`grep` 无匹配被计为失败的问题。缓存升级至 4.41，各渠道首次查询会重新解析日志。
- Codex 按会话累计用量识别重复上报的 `token_count`，避免重复计算请求数、Token 和成本。跨日查询与增量解析沿用相同口径。缓存升级至 4.40，首次刷新会重新解析 Codex 日志。
- 排除 DSH 子会话继承的父日志，避免重复统计消息、Token、工具调用和失败。提问导出与浏览器索引使用相同边界。缓存升级至 4.39，首次刷新重新解析 DSH 日志，其他渠道可复用 4.37、4.38 的文件统计。
- 补记 DSH PTC 子调用，按调用 ID 去重并关联结果，识别结构化退出码。统计时跳过固定的静默 Git 环境清理前缀。
- 复合命令失败无法定位时单列未归因次数，独立 rg 无输出且退出码为 1 时按无匹配处理。缓存升级至 4.35，首次查询需重建。
- **Codex `.jsonl.zst` 归档未解析**：主解析路径此前直接把单帧 zstd 归档当普通 JSONL 读取，导致大量关闭后的 Codex 会话没有进入统计。现在 rollout reader 会透明解压；归档按不可变文件全量解析，未变化文件仍按 `size+mtime` 复用。
- **pi/DSH 命令失败未归因到命令族**：`recordPiToolCall` 调用 `recordStructuredToolInputLocked` 后未把解析出的 `CommandName` / `ChainCommands` 回写到 pending 调用，导致工具结果只计入 tool 统计，`BashCommandStats` 的失败/missing 结果长期为 0。现同步回写 pending，pi 与 DSH 的命令族分层可正确累计失败结果。
- **ZCode 非零退出码被当作成功**：新版 ZCode 会把 Bash 非零退出码记成 `status=completed` + `tool_usage.exit_code != 0`，此前 parser 只看 `status=error`，命令失败率被低估。现在 completed + 非零 exit_code 也按 `bash/exit_code_N` 计入确认失败。
- **OpenCode Bash 非零退出码被当作成功**：`status=completed` 但 `state.metadata.exit != 0` 的 Bash 结果此前只可能进入疑似失败路径；现在直接按 `bash/exit_code_N` 计入确认失败。
- **DSH tool/result 顶层 error 字段未计入失败**：DSH 会在 `data.error.name/code` 中记录 `CodeRunFailedError`、`FsError/FS_PATCH_MISMATCH`、`WebError/...` 等结构化失败，此前 parser 只读取 `message.isError`，导致确认失败率被低估。现在顶层 error 会按错误码归类；`run_code`/`cua_run_code` 的执行失败也能进入工具统计。
- **确认失败与疑似失败口径分离**：无结构化错误信号时，工具输出文本命中失败关键词只记 `suspect_*` 疑似失败，不计入确认失败率；`sum` / `err` 的 Top 失败原因只展示确认失败，疑似原因单独展示（`suspected_by_reason`）并可下钻，避免读日志、grep error 等正常调用把失败率拉高。
- **模型请求数与 token/成本重复计数**：一次 API 响应在 transcript 里被拆成多条 assistant 记录（`thinking`/`text`/`tool_use` 各一条），Claude 还会把同一份 `usage` 原样重复写在这几条记录上（实测 572 个多记录响应中 535 个 usage 完全相同，最多重复 8 次）。此前按记录逐条记账，导致请求数虚高约 2.3 倍、token 与成本虚高约 2.0 倍。现按 `message.id` 去重，`tok`/`sum` 与缓存口径同步修正（实测某机器 `--provider claude -p all` 由 1,919 请求 / 209.0M token 修正为 844 / 103.6M）。无 `message.id` 的记录保持逐条计数。
- **`-p 7d/30d/90d` 排除当天数据**：时间窗口的 `End` 被归一到"今天 00:00"，当天进行中的会话整段消失（实测 24h 结果集反而大于 30d）。`End` 改为当天 23:59:59。
- **上下文压缩缺少代价证据**：`system/compact_boundary` 行此前未被采集，现在压缩次数、释放的 token、压缩自身耗时与单次压缩前的上下文峰值都会进入按天快照，可在 `tok` 与 Web 中查看（Claude 与 Qoder 都写这类记录）。
- **Web 忽略 `--data` 参数**：Dashboard 收到带 `provider=claude`/`codex` 的请求时，会无条件把数据目录重置为该 provider 的默认目录（如 `~/.claude`），导致用户通过 `--data` 指定的自定义数据目录被丢弃、预建缓存无法复用、每次请求都全量重扫并触发 60s 超时（HTTP 408）。现新增 `Config.DataDirExplicit` 标记：用户显式传入 `--data` 时，切换 provider 不再覆盖数据目录。
- **损坏 JSONL 行导致解析死循环**：当 `projects/*.jsonl`、`history.jsonl` 或 Codex session 文件中存在被 NUL 字节污染的损坏行（崩溃/截断写入的产物）时，流式 `json.Decoder` 既不返回 EOF 也不前移读取位置，配合“遇错 continue”的循环会陷入 100% CPU 死循环。现改为有内存上限的逐行读取与 `json.Unmarshal`，可安全跳过损坏行并继续解析其余有效行。

## [0.2.0] - 2026-07-04

### 新增
- **Codex provider 支持**：新增 `--provider codex`，支持解析 `~/.codex/sessions/*.jsonl` 与 Codex SQLite 日志，CLI / Web / 缓存输出统一携带 provider 信息。
- **Web provider 切换**：Dashboard 顶部支持在 Claude Code 与 Codex 之间切换，按 provider 独立加载、缓存和重载数据。
- **Provider 缓存隔离**：Claude Code 与 Codex 使用独立缓存目录与加载锁，避免不同 provider 的数据互相污染；冷缓存构建期间 API 会按 provider 单独等待。
- **Codex 深度分析**：解析 Codex session、turn、tool call、模型、Token、上下文压缩、预算时间线、patch diff、文件编辑与失败原因。
- **Codex hook 统计**：从 `~/.codex/logs_2.sqlite` 读取 hook trace，统计 `run_hooks_and_record_inputs`、`run_turn_stop_hooks` 与 app-server hook 事件，并关联 session。
- **Codex Plan 分析**：识别 `update_plan` 步骤，统计进入 / 退出 / 重入、步骤状态分布、Top steps 与涉及 session。
- **GPT / Codex 成本估算**：补充 GPT 模型价格映射与人民币估算，支持在 `tok` 与 Web 成本面板中查看 Codex token 与费用。

### 改进
- **Provider-aware Dashboard**：Codex 下隐藏没有可靠数据来源的 Skill、Agent 空卡片；Plan 卡根据数据自动切换为 Claude 的 Plan 文件视图或 Codex 的 Plan 步骤视图。
- **Codex 主题样式**：Codex provider 下使用更贴近 Codex 的视觉配色，同时保留 Claude Code 默认主题。
- **Token 明细**：扩展输入、输出、缓存读取、推理与上下文窗口相关统计，提升 Codex 成本解释能力。
- **Web 缓存加载体验**：修复启动后 provider 数据不刷新、旧缓存覆盖新请求、构建锁导致 provider 切换响应异常等问题。
- **日志解析结构**：抽象 provider 日志发现与解析入口，为 Claude Code / Codex 共用聚合、缓存、CLI 和 API 管线。

### 移除
- **Web provider auto 选项**：移除前端 `Auto` provider，默认显示 Claude Code，用户显式切换 Codex。
- **全局缓存耦合**：清理单例式缓存依赖，避免 Web 多 provider 场景下缓存状态串线。
- **旧 Dashboard 解析遗留代码**：删除不再使用的旧前端解析与辅助逻辑。

### 修复
- **Provider 显示与筛选**：修复 Web 首行 provider 显示错误、API query 未透传 provider、时间范围切换后 provider 数据不一致的问题。
- **Codex 缓存刷新**：修复 Codex 缓存版本、增量重建和首轮加载下 hook / plan / event 数据缺失的问题。
- **诊断证据可靠性**：改进诊断 ID 匹配、异常 session 解释、Bash 错误文本降噪和 session 计数一致性。
- **构建与发布**：保持 release notes 从 changelog 生成，清理 release workflow 中无意义说明。
- **发布版本元数据**：同步 Go toolchain 到 1.26.4，并将 Web package 版本标记为 0.2.0。

## [0.1.2] - 2026-06-20

### 新增
- **Web Dashboard 全面重构**：前端从「原生 JS + ECharts」迁移到「React + TypeScript + Vite + Tailwind + Recharts + TanStack Query」，源码独立到 `web/`，构建产物经 Go `embed` 内联进单二进制。
  - 19 个图表全部迁移到 Recharts（双轴组合图、饼图、堆叠柱、条件着色）。
  - KPI 卡（数字 + sparkline）、诊断建议卡（severity + 证据 + 动作）、证据下钻面板（5 个 tab 表格：失败 / 命令 / Token / Session / 工具）。
  - filter 联动：模型 / 工具 / 原因下拉（候选项稳定，选中后仍可切换）+ 项目搜索，全部同步到 URL search params。
  - 暗色模式（亮 / 暗一键切换，图表通过 CSS 变量自动适配）。
- **Anthropic 风视觉**：暖色设计系统（claude.ai 风赤陶橙 + cream 底），双字体（Geist 正文 + Newsreader 衬线标题），对标 PostHog 结构 + claude.ai 配色。
- **GitHub Actions CI**：`verify`（gofmt / vet / test / build）+ 5 平台交叉编译（linux / darwin × amd64 / arm64 + windows / amd64）并上传 artifact。

### 改进
- **CLI 命令体系**：统一命令注册与分发，CLI help 收敛为 web-only 与自描述 flags。
- **Token 显示**：十亿级 Token 用 `B` 替代 `G`，避免与 Giga 混淆。
- **每模型下钻**：跨分析模块支持按模型维度下钻。
- **构建链**：`make build` 含 `web-build`（pnpm 前端），`make release` 依赖 `web-build` 保证多平台前端一致；前端 `code-split`（react / recharts / query / fonts 独立 chunk，业务首屏 gzip ~20KB）。
- **数字规范**：所有百分比统一两位小数；Dashboard 改为全宽布局适配数据密集场景。

### 移除
- **旧 ECharts 前端**：删除 `echarts.min.js`（1MB）等共 1.2MB 旧资源。
- **旧首页**：`/` 重定向到 `/dashboard`，删除旧蓝灰欢迎页 HTML（57 行）。
- dead code（`timeFilterFromAPIPreset`）。

### 修复
- **双轴图 tooltip**：修正 Recharts formatter 用 series `name`（非 dataKey）判断，失败率 / 错误率不再误显示为失败数。
- 忽略工作区误产生的 `insights` 二进制，并补充构建规则说明。

## [0.1.1] - 2026-06-15

### 新增
- **诊断推荐系统 (`rec`)**：新增结构化诊断命令，支持按时间范围查询，输出证据摘要、触发条件、根因候选、建议动作和下钻命令。
- **快速诊断下钻**：`rec` 支持 `--detail` 参数展示详细诊断信息，包含指标值、阈值对比和数据来源引用。
- **Prompt 分析诊断**：新增 Prompt Profile 诊断维度，分析用户输入模式、命令分布和交互特征。
- **可配置 Bash 命令规则**：支持通过 `rules/bash.yml` 自定义 Bash 命令分类规则，新增风险等级标记和模式匹配。
- **Bash 链式命令解析**：完整解析 `&&` / `;` 链式命令的每个段，独立统计各段执行结果和风险检测。
- **Skill 分析 Dashboard**：新增 Skill 使用统计面板，展示 Slash Command 调用频率、成功率和分布趋势。
- **交互式 Dashboard API**：新增 `/api/interactive/*` 系列接口，支持下钻查询、动态筛选和实时数据联动。
- **Dashboard 高级筛选**：支持多维度组合筛选（项目、模型、时间范围、工具类型），前端筛选逻辑后移至 API 层提升精度。
- **运行时覆盖索引**：新增过滤后的运行时事件覆盖索引，加速特定工具和时间范围的查询性能。
- **性能上下文元数据**：缓存和解析结果携带性能元数据（解析耗时、记录数、时间范围），辅助调试和监控。

### 改进
- **诊断规则引擎**：引入 `rules/diagnostics.yml` 配置文件，支持可维护的阈值、指标定义和触发解释。
- **诊断性能优化**：预计算轻量级诊断缓存，避免重复聚合，大幅提升 `rec` 命令响应速度。
- **Session 下钻命令 (`ses`)**：新增会话生命周期分析 CLI，支持查看长会话、高失败会话和 Plan/Task 信号。
- **Bash 命令族分析 (`cmd`)**：新增 `cmd` 命令用于 Bash 命令族统计、具体命令查看和高风险命令识别。
- **缓存重载机制**：支持通过 API 和 CLI 触发缓存重建，规则文件变更时自动失效相关缓存。
- **文档体系重组**：拆分冗余文档，新增 `docs/diagnostics.md`、`docs/architecture.md` 和精简版 `docs/fallbacks.md`。

### 移除
- **旧版 stats API**：移除 `/api/stats` 接口，统一使用 `/api/data` 和新的交互式 API。

### 修复
- **运行时工具信号命名**：统一 runtime event 中的工具信号字段命名，消除歧义。
- **缓存行为澄清**：明确缓存命中、未命中和重建的条件判断逻辑，改进日志输出。

## [0.1.0] - 2026-06-12

### 新增
- **CLI-first 使用方式**：默认运行 `cc-insights` 输出最近 30 天摘要，`web` 命令启动本地 Web Dashboard，适合终端和 AI Agent 直接调用。
- **统一短命令体系**：提供唯一命令集 `sum`、`err`、`why`、`tok`、`web`，分别用于总览、失败来源、失败样例下钻、Token/成本和 Web Dashboard。
- **AI 友好输出**：CLI 支持 table、JSON、Markdown 输出，提供 `-p`、`-j`、`-m`、`-f`、`-n` 等短参数，stdout 保持结果输出，便于脚本和 AI 读取。
- **失败分析 CLI**：`err` 按失败原因、工具、模型组合拆解失败来源，`why` 支持按 reason、category、tool、model、project、session 过滤并输出失败样例。
- **Token 与成本分析 CLI**：`tok` 输出 Token 总量、模型消耗、项目消耗和会话消耗，数字使用紧凑单位展示。
- **Web Dashboard**：提供 Claude Code 使用数据仪表盘，支持默认局域网可访问的单机 Web 服务。
- **Dashboard 时间范围筛选**：支持 24h、7天、30天、90天、全部和自定义日期范围，核心图表随筛选范围联动。
- **基础使用趋势图表**：展示每日活动趋势、Slash Commands 使用排行、Runtime 工具信号、每日会话趋势、项目活跃度、星期活动分布、模型使用和工作时段分布。
- **失败来源图表**：按原因、工具和模型展示失败来源，辅助定位常见错误模式。
- **Session 生命周期分析**：展示会话数量、消息量、工具调用、生命周期事件、会话持续时间和异常信号。
- **Task / Plan 结构分析**：分析计划模式、任务状态、提醒信号、Plan 文件引用和目标状态，用于评估 Claude Code 工作流质量。
- **工具与文件操作分析**：统计工具调用成功率、缺失结果、慢调用、文件热点、文件编辑失败和 Bash 命令风险。
- **运行时分析面板**：解析 runtime 事件、agent 工具调用、hook、skill、budget、opened file 等 debug 日志信息。
- **成本与模型分析**：从 Claude Code project JSONL 中解析模型、Token、缓存读取、项目和会话维度的消耗。
- **数据解析能力**：支持解析 `history.jsonl`、`projects/*.jsonl`、`sessions-index.json` 和 `debug/` 日志目录。
- **AssistantMessage thinking 解析**：支持 Claude thinking 类型内容，兼容不同字段命名的 Token usage 结构。
- **并发解析引擎**：对 history、projects 和 debug 日志进行并行解析，`projects/*.jsonl` 使用 `ParseProjectsConcurrentOnce` 单次遍历聚合多类统计。
- **缓存系统**：使用 `CacheBuilder` 预聚合并持久化缓存，按时间范围查询，基于文件修改时间判断是否重建。
- **性能基准与大数据支持**：面向 GB 级 Claude Code 数据目录优化解析和缓存流程，README 记录 2.2GB 数据集下的性能测试结果。
- **HTTP API**：提供 `/api/data`、交互式下钻接口和 `/api/reload`，支持前端数据读取、大屏联动和手动刷新。
- **单文件部署**：静态资源嵌入 Go 二进制，支持静态链接构建和跨平台发布包。
- **测试覆盖**：覆盖解析器、缓存、API、会话分析、失败分析、成本分析、CLI 命令规范和一致性检查。
- **项目文档**：README 提供快速开始、CLI 用法、API 示例、性能测试和开发命令说明。

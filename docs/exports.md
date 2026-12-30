# 日报导出与跨设备合并

[返回首页](../README.md) · [命令参考](cli.md) · [缓存恢复](cache.md)

| 要回答的问题 | 命令 | 时间与格式 |
| --- | --- | --- |
| 每天用了多少 Token、调用了多少工具？ | `sum --daily` | 设备本地日期，JSONL v2 |
| 每天本人提问多少次？ | `rec --prompts --prompt-stats` | 北京时间，单个 JSON 对象 v1 |
| 哪些提问计入摘要？ | `rec --prompts --prompt-details` | 北京时间，逐条 JSONL |
| 各渠道每天记录了多少条输入？ | `rec --prompts --daily` | 本地日期，表格，含子代理来源 |
| 查看过滤后的消息文本 | `rec --prompts --export -` | JSONL，包含文本，分享前检查 |

提问导出默认扫描可用渠道。只分析一个渠道时显式指定 `--provider`，例如 `--provider codex`。设备别名应唯一、稳定且不含个人信息。自动化脚本只读取 stdout，单独保存 stderr 并检查退出码。带项目或会话筛选的局部结果不要覆盖完整日报。

## 每日用量

```bash
cc-insights sum --demo --daily --provider all --device demo --out -
cc-insights sum --daily --provider all --device laptop --out usage.jsonl
cc-insights sum --daily --provider all --device laptop --out usage.jsonl --watch 5m
```

首条命令仅输出合成数据。后两条读取本地历史，分别执行一次和每五分钟刷新一次。`sum --daily` 遍历所选渠道的全部缓存日期，需要截取时间段时按导出行的 `date` 筛选。

- 默认设备名取主机名，默认文件为 `~/.cc-insights/digest/daily-<device>.jsonl`。`--out -` 只输出当前快照。
- 每行对应 `(device, provider, date)`。默认写文件时按键合并，保留本次未出现的旧行。跨设备汇总时先按键取 `exported_at` 最新的一条，再按渠道和日期求和。比较导出时刻前先解析时区。
- `messages` 和 `hourly` 统计模型回复。`sessions` 是当日会话数，跨日不可直接相加去重。`tool_calls`、`failures`、`suspected`、`missing`、`failure_reasons` 分别记录调用量、确认失败、疑似失败、缺失结果和失败分布。
- `tokens`、`cache_read`、`cache_write`、`models` 和 `projects` 用于分析用量。注意[缓存字段差异](providers.md)，汇总端应统一定价。项目路径可能包含个人信息。

工具与用量按各自事件时间计入，所以可能出现零回复但有消耗的日期。`tz` 是当日开始时的 UTC 偏移。夏令时回拨时，同名小时合并，跳过的小时记零。`day_zone` 标记分日方式，不能作为 IANA 时区名使用。

## 迁移已有日报

从 4.41 及更早的缓存升级，或更改设备时区时，按以下步骤处理。**不要对唯一的历史文件执行 `--rewrite`**，它会移除本次未导出的其他设备、渠道和日期。

1. 暂停旧定时任务，保留原始日志、旧日报和设备别名。旧版可能把 UTC 日期标为本地偏移，只看 `tz` 无法判断日期是否正确。
2. 沿用原设备别名，指定全新的文件和缓存路径。下例假设别名为 `laptop`。

   ```bash
   cc-insights sum --daily --provider all --device laptop --cache ./verify-cache --out ./verify-daily.jsonl
   ```

3. 逐渠道检查 stderr、日期覆盖、跨午夜前后的消息数、Token 和工具调用。旧版可能漏掉只有消耗的日期。不同分日方式的小时消息数无法精确换算 Token 和会话数。
4. 同一设备、渠道的 `day_zone` 不一致或旧行缺标记时，默认合并会报错并保留旧文件。确认覆盖完整后，整体替换对应设备和渠道的数据，并清理下游已不存在的旧日期键，再恢复定时任务。
5. 若原始日志不完整，单独归档旧分区，标注无法重算的日期。新旧日报不要叠加求和。

## 提问摘要

```bash
cc-insights rec --demo --prompts --provider all --prompt-stats --device demo
cc-insights rec --prompts --provider all --prompt-stats --device laptop --start 2026-01-01 --end 2026-01-02
```

`--device` 必填。摘要默认全历史，`24h`、`7d`、`30d`、`90d` 分别覆盖含今天的 1、7、30、90 个北京时间自然日。指定起止日期时包含两端。为了识别跨日追问，即使只查一天也会扫描历史。

先检查 `channels`，再处理 `rows`。`ok` 表示完成扫描，缺行的日期未读到消息。`missing` 表示缺少文件或数据库，`error` 表示读取、解析或过滤失败。后两种状态应保留旧数据并提示缺口。部分成功退出 0，全部渠道不可用时仍输出状态，退出码非零。

- `v` 为协议版本，`generated_at` 为 UTC 采集开始时间，`tz` 固定为 `+08:00`。按设备、渠道、日期替换同键摘要，重复采集不累加。
- `raw_messages` 包含重复、子线程及外部来源。`prompts` 仅保留手工或来源为空的非空输入，排除子线程，按渠道、会话、时间（秒）和清理脱敏后的文本去重。
- `characters` 按 Unicode 码点计数。`kinds` 与 `hourly`（0–23 时）各自合计等于 `prompts`。摘要不含提问正文，仍应检查设备别名和自定义主题名。

## 在来源设备核对明细

明细必须指定一个具体渠道和起止日期。与摘要使用相同的过滤规则。下面的 PowerShell 示例按会话追溯失败。

```powershell
$bucket = @('rec','--prompts','--provider','claude','--prompt-details','--start','2026-01-02','--end','2026-01-02')
$rows = @(cc-insights @bucket | ForEach-Object { $_ | ConvertFrom-Json })
$rows.Count
if ($rows.Count -gt 0 -and $rows[0].session) {
  $sid = $rows[0].session
  cc-insights @bucket --session $sid --context
  cc-insights ses --provider claude -p all --session $sid -j
  cc-insights why --provider claude -p all --session $sid -j
}
```

明细包含时间、项目、会话、类型和脱敏文本。`--context` 会附上前一条助手回复的末尾，最多 600 个字符。`--kind task` 可筛选任务。Codex 优先使用 `id`，其次 `session_id`，都缺失时使用日志路径。只有提问、尚无模型回复的会话可能不在 `ses` 或 `why` 中。

`--prompt-stats` 与 `--prompt-details` 二选一，不能和 `--export` 或 `--daily` 混用。`--data` 要配合单一渠道。`--session` 精确匹配，`--project` 按路径片段匹配，组合时取交集。

## 自定义主题

给摘要和明细加 `--topic-rules topics.json`。设备别名和主题名限 1–64 个字母、数字、下划线或短横线。

```json
[
  {"name":"build","pattern":"compile|build"},
  {"name":"test","pattern":"unit test"}
]
```

每条只分配一个主主题。取最后一个 `## My request:` 之后的内容，否则去掉引用聊天、环境和批注段。在前 6000 个码点上用 Go 正则忽略大小写匹配，按不同完整匹配串数量选最高分，同分取文件顺序，未命中为 `other`。

同一会话内，未命中的 `followup`、`continue` 或 `approval` 若不超过 32 个码点，且距上次直接命中大于 0、至多 30 分钟，会沿用其主题。推断不刷新时间，其他未分类消息清除锚点。`topics` 为总分布，`inferred` 是推断子集，空分布省略。明细可用 `--topic build` 或 `--inferred-only` 过滤。

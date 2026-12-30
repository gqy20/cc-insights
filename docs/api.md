# Web API

[返回首页](../README.md) · [命令参考](cli.md) · [诊断字段](diagnostics.md#读取结构化报告)

## 用演示数据验证

```bash
cc-insights web --demo --addr 127.0.0.1:8932
```

在另一个终端查询。请求中的 `Accept-Language` 可选择诊断语言。用户输入、项目路径和失败输出保留原文。

```bash
curl -fsS http://127.0.0.1:8932/api/version
curl -fsS 'http://127.0.0.1:8932/api/overview?preset=30d'
curl -fsS -H 'Accept-Language: en' 'http://127.0.0.1:8932/api/diagnostics?id=command.repeated_failure'
```

演示诊断的 `data.recommendations[0].id` 应为 `command.repeated_failure`，`trigger.value` 为字符串 `"3"`。客户端请先检查 HTTP 状态码和 `success`，再读取 `data`。

## 接口

以下路径均以 `/api/` 开头。除刷新也接受 POST 外，示例均用 GET。

| 路径 | 返回内容 |
| --- | --- |
| `version` | 顶层 `version`、`commit`、`buildDate` |
| `data` | 主图表数据，含 `provider_capabilities`、`daily_trend`、`tool_analysis` 和 `tool_performance` |
| `overview` | `summary`、`trend`、`top` 和诊断摘要 |
| `diagnostics` | `rec` 的结构化诊断，支持 `id`、`category`、`severity`、`target`、`detail` |
| `detail/failures` | 筛选条件、命中统计与失败样例 |
| `detail/commands` | 命令与命令族，支持 `family` |
| `detail/tokens` | 模型、项目、会话用量及成本 |
| `detail/sessions` | 会话时长、失败和工作流信号 |
| `detail/tools` | 工具分类与慢调用 |
| `timeline` | `start`、`end`、`days` |
| `command-compare` | 命令失败率分组对比 |
| `prompt-compare` | 跨渠道输入条数 |
| `browser` | AI 浏览器活动及最近记录 |
| `reload` | 刷新所选渠道，`force=1` 强制刷新。顶层返回 `status`、`duration_sec`、`messages`、`sessions` 等 |

`data` 和 `browser` 使用 `success`、`data` 包装。总览、诊断、详情、时间轴和对比接口还返回 `meta`，包含 `source`、`cache_version`、`generated_at`、`runtime_ms`、`time_range` 等信息。

## 查询参数

| 参数 | 行为 |
| --- | --- |
| `provider` | [渠道标识](providers.md)。总览和详情默认沿用服务启动配置。显式 `--data` 保留自定义目录 |
| `preset` | 默认 `30d`，也支持 `24h`、`7d`、`90d`、`all` |
| `start`、`end` | 成对传入 `YYYY-MM-DD`，含首尾日期，覆盖预设 |
| `project`、`session` | 项目路径片段、会话 ID |
| `tool`、`model`、`reason` | 工具、模型和失败原因。可组合的维度取决于索引 |
| `limit`、`samples` | 限制结果数与样例数，`samples` 默认跟随 `limit` |

```text
GET /api/data?provider=codex&start=2026-12-23&end=2026-12-29
GET /api/detail/failures?reason=exit_code_1&samples=3
GET /api/detail/tokens?project=bookshop
GET /api/detail/sessions?session=demo-checkout-0
GET /api/detail/tools?tool=exec_command
```

## 对比与浏览器

### GET /api/command-compare

按 `project`、`model` 和 `family` 筛选。`providers` 与 `skipped_providers` 记录纳入和跳过的渠道，`provider_capabilities` 说明确认失败信号。网页对比独立于总览渠道选择。

`strata` 各行保留渠道、项目、模型和命令族，给出 `call_count`、`failure_count`、`missing_result_count`、`unattributed_count`、`failure_rate`、`failure_rate_ci_low`、`failure_rate_ci_high` 和 `low_sample`。低样本解释见[诊断指南](diagnostics.md#跨渠道比较)。`force=1` 跳过 5 分钟报告缓存，渠道缓存变更也会使旧报告失效。

### GET /api/prompt-compare

按时间与 `project` 筛选。`total` 是人类输入总条数，含子代理来源。`channels` 和 `daily` 使用 `:sub` 后缀区分子代理。`latest_date`、`latest_count` 是最近有记录的本地日期和条数。与[去重提问摘要](exports.md#提问摘要)的时间和来源口径不同。

网页点击「加载」时才扫描。`force=1` 跳过 10 分钟内存缓存。使用自定义数据目录时只读取对应渠道。

### GET /api/browser

默认汇总 Codex、Claude Code、DSH。可按 `provider`、`domain`（含子域名）、`project`（目录名）和时间筛选。`records` 最多 100 条，优先最近导航。`days`、`domains`、`projects`、`providers`、`tools` 提供分组汇总。详见[事件口径](cli.md#仪表盘与浏览器活动)。

## 覆盖范围

筛选后的 `coverage` 用于判断结果能否代表全量。`exact` 表示可精确重算，`sample` 表示仅来自样例，`unavailable` 表示缺少所需维度。图表没有数据时，再检查 `provider_capabilities`。例如 Codex 未提供缓存写入量，不能当作写入零次。

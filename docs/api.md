# Web Dashboard API

cc-insights 的 Web Dashboard 基于本地 HTTP API，默认监听 `:8932`，所有接口返回统一 JSON。本页是接口参考；快速上手见 [README](../README.md)。

## 主数据接口

### GET /api/data

获取筛选后的主数据（驱动 Dashboard 全部图表）。

```
GET /api/data?preset=7d
GET /api/data?preset=custom&start=2025-12-01&end=2026-01-08
GET /api/data?preset=7d&project=cc-insights&model=claude-sonnet-4-6&reason=timeout
GET /api/data?preset=7d&provider=codex
```

**参数：**

| 参数 | 说明 |
|------|------|
| `provider` | 数据源：`claude` \| `codex`。Web 默认 `claude`，切换 provider 会使用独立缓存 |
| `preset` | `24h` \| `7d` \| `30d` \| `90d` \| `all` \| `custom` |
| `start` / `end` | 自定义范围起止日期（`YYYY-MM-DD`），仅 `preset=custom` 时生效 |
| `project` | 按项目路径片段过滤 |
| `model` | 按模型名过滤 |
| `tool` | 按工具名过滤 |
| `reason` | 按失败原因过滤 |
| `session` | 按 Session ID 过滤 |

**响应示例：**

```json
{
  "success": true,
  "data": {
    "timestamp": "2026-06-15 16:02:07",
    "time_range": {
      "preset": "7d",
      "start": "2026-06-08",
      "end": "2026-06-15"
    },
    "commands": [
      {"Command": "/tdd", "Count": 115},
      {"Command": "/gh", "Count": 31}
    ],
    "hourly_counts": { "10": 53, "11": 44, "15": 137 },
    "daily_trend": {
      "dates": ["2026-06-09", "2026-06-10"],
      "counts": [7765, 7849]
    },
    "runtime_tools": [
      {"Tool": "search_web", "Server": "jina", "Count": 1543}
    ],
    "sessions": {
      "total_sessions": 89,
      "peak_date": "2026-06-12",
      "peak_count": 23,
      "valley_date": "2026-06-08",
      "valley_count": 2
    },
    "project_stats": {
      "projects": [
        {"project": "/path/to/project", "session_count": 0, "message_count": 892}
      ],
      "total_messages": 15420,
      "total_sessions": 89
    },
    "model_usage": [
      {"model": "claude-sonnet-4-6", "count": 120, "tokens": 450000}
    ]
  }
}
```

## 交互式分析接口

用于 Dashboard 的下钻面板和大屏联动，复用同一组过滤参数。后端先按时间范围加载 `DashboardData`，再通过统一 filter 入口裁剪主数据、诊断和详情报告：

```
GET /api/overview?preset=7d
GET /api/diagnostics?preset=7d&detail=true
GET /api/diagnostics?preset=7d&id=performance.slowest_call
GET /api/overview?preset=7d&provider=codex
GET /api/detail/failures?preset=7d&reason=timeout
GET /api/detail/commands?preset=7d&family=test
GET /api/detail/tokens?preset=7d&project=cc-insights
GET /api/detail/sessions?preset=7d&session=<id>
GET /api/detail/tools?preset=7d&tool=Bash
GET /api/command-compare?preset=30d&project=8bit&model=GLM-5.4&family=test
GET /api/command-compare?preset=30d&force=1
GET /api/prompt-compare?preset=24h&project=8bit
GET /api/timeline?preset=all
```

## 元数据与可信度

所有交互式接口返回统一 `meta`，包含数据源、缓存版本、时间范围、过滤条件和运行耗时。`/api/data` 接受同一组过滤参数，前端会用同一个 filter 同步刷新主图表和下钻面板。`provider` 会参与缓存选择和 query key，Claude Code 与 Codex 不共享缓存快照。

当前 Web 同时保留两层数据面：

- `/api/data`：主图表使用的完整 `DashboardData`，也是兼容接口。响应携带 `provider_capabilities`，用于区分字段为 0 与源数据无字段。
- `/api/overview`、`/api/diagnostics`、`/api/detail/*`、`/api/command-compare`、`/api/timeline`：按页面区域拆分的交互式接口，适合下钻和轻量刷新。

新增接口时优先复用现有 filter 和 report builder，不要绕过 `coverage` 语义新增一套独立筛选规则。

### GET /api/command-compare

返回跨渠道命令失败率分层，Web「跨渠道对比」页使用此接口。该接口固定比较全部渠道，不跟随总览页的 provider 选择；仍复用当前 URL 的时间、项目、模型和命令族筛选。

```
GET /api/command-compare?preset=30d&project=8bit&model=GLM-5.4&family=test
```

**响应字段：**

- `providers` / `skipped_providers`：纳入和跳过的渠道。
- `strata`：分层数组，每项包含 `provider`、`project`、`model`、`family`、`call_count`、`failure_count`、`missing_result_count`、`failure_rate`、`failure_rate_ci_low`、`failure_rate_ci_high`、`low_sample`。
- `provider_capabilities`：各渠道确认失败信号和缓存字段口径，前端可用于 tooltip 与缺失字段展示。
- `insights`：样本量、最高失败率分层和口径待核验提示。
- `force=1`：跳过 5 分钟命令对比报告缓存，重新聚合全部 provider。

失败率口径为确认失败 / 调用数；疑似文本失败不计入失败率，missing 单独展示。后端会用 provider cache 指针、版本、规则哈希和构建时间生成指纹；provider 缓存重载后旧报告自动失效。命中缓存时 `meta.source` 为 `command-compare-cache`。

### GET /api/prompt-compare

返回跨渠道人类提示词数量，Web「跨渠道对比」页的提示词面板使用此接口。该接口固定扫描全部渠道，不跟随总览页 provider；支持当前时间范围和项目过滤。

```
GET /api/prompt-compare?preset=24h&project=8bit
GET /api/prompt-compare?preset=30d&force=1
```

**响应字段：**

- `total`：时间范围内人类提示词总数，含子代理来源。
- `latest_date` / `latest_count`：有记录的最新本地日期和总数，含子代理来源。
- `channels`：按渠道和子代理来源汇总；子代理以 `:sub` 后缀区分，例如 `claude`、`dsh:sub`。
- `daily`：按本地日期升序给出每日总数与各渠道计数；`counts` 同样区分主会话与 `:sub` 子代理。
- `force=1`：跳过短时内存缓存，重新扫描全部渠道日志。

首次跨全渠道扫描可能较慢，前端面板默认不自动请求，需点击“加载”；结果缓存命中后刷新很快。

## Provider 差异

API 尽量返回统一结构，但不同 provider 的可用信号不同：

- Claude Code：完整支持 hooks、skills、tasks、Plan 文件、debug runtime 信号。
- Codex：支持 session、tool、token、成本、失败、Plan steps、hook trace、patch diff 和上下文/预算信号；当前没有可靠的 skill invocation 和非 main agent 数据时，前端会隐藏对应卡片。
- DSH / OpenCode / pi / ZCode / Qoder：可用信号由 `provider_capabilities` 标注；源数据未提供的字段不得按 0 解释。

调用方不应把缺失字段等同于错误。需要判断某个图是否可展示时，应优先看对应数组/计数是否存在实际数据，并结合 `provider` 和 `coverage`。

Dashboard 响应会附带 `coverage` 元数据，说明每个图在当前筛选下的可信度：

- `exact`：可由缓存索引精确计算。
- `sample`：只能基于样例下钻，不能代表完整总体。
- `unavailable`：当前组合筛选没有精确数据支撑，前端会显示空态原因。

每日趋势已支持时间范围、项目、Session、工具、失败原因和模型的部分组合精确联动，例如 `project + tool`、`project + reason`、`project + model`、`session + tool`、`session + reason`、`session + model`。无法精确重算的图表不会展示全局数据，避免造成假联动。

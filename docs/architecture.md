# 架构与代码入口

[贡献指南](../CONTRIBUTING.md) · [数据源](providers.md) · [缓存](cache.md) · [API](api.md)

Go 后端位于 `cmd/insights/`，使用单个 `main` 包。以 `rec --provider codex` 为例，运行路径如下。

```text
cli_registry.go → cli.go / config.go
  → cache_builder.go → codex_parser.go + codex_hooks.go
  → ProjectAggregate → cache_store.go
  → CacheFile.QueryByTimeRange → DashboardData
  → cli_recommend.go → cli_output.go
```

## 从日志到报告

| 边界 | 代码入口 | 职责 |
| --- | --- | --- |
| 命令 | `cli_registry.go`、`cli.go` | 注册命令和选项，解析时间与渠道，选择报告 |
| 数据发现 | `config.go`、`cache_builder.go` | 选择默认或自定义目录，按渠道列出文件 |
| 事件解析 | `project_parser.go`、`parser.go`、各渠道的 `*_parser.go` | 识别会话、模型、请求和工具结果，处理渠道特有的重复事件 |
| 命令分析 | `command_file_analysis.go`、`shell_analysis.go`、`command_repeats.go` | 分类、解析退出码、区分常驻进程和聚合重复失败 |
| 统计 | `aggregate.go`、`aggregate_finalize.go` | 合并文件统计，生成模型、项目、会话和性能数据 |
| 缓存 | `cache.go`、`cache_store.go`、`cache_all.go` | 读取分块、按需还原和跨渠道合并 |
| 报告 | `api.go`、`api_filter.go`、`cli_*.go` | 组装公共数据，按筛选条件构建报告 |
| 展示 | `cli_output.go`、`i18n.go`、`web/src/` | CLI 输出、本地化和 React 仪表盘 |

`ProjectAggregate` 统一由 `newProjectAggregate()` 初始化。文件级缓存还原、实时解析和空结果路径需要保持同一组字段。`DashboardData` 是 CLI 与网页共享的分析数据结构。

## 查询与归因

日级统计负责总量与趋势，`DailyRuntime` 保存日期维度的运行统计。`DailyProjectRuntime` 与 `DailySessionRuntime` 分别支持按项目和会话进一步筛选。查询时按需要加载分块，跨日会话按标识去重。

`CommandStrata` 按日期、项目、模型、命令族聚合。跨渠道对比保留渠道身份，归一化模型名和项目路径。缺少精确索引时，按[覆盖范围](api.md#覆盖范围)标出样例或不可用状态。

## 独立读取路径

- `net` 通过 `browser_events.go` 解析浏览器工具记录，`browser_index.go` 单独维护索引。查询无需读取用户浏览器历史。
- `rec --prompts` 的画像走 `prompt_analysis.go`。消息导出、去重摘要和主题推断分别由 `human_message_export.go`、`prompt_stats.go` 和 `prompt_topics.go` 处理。详见[导出指南](exports.md)。
- `--demo` 由 `demo.go` 在临时根目录生成合成的 Codex 和 Claude Code 日志，随后复用正常命令和解析流程。

## Web 与语言

`main.go` 注册 HTTP 路由并嵌入 `static/dist/`。React 前端使用 Vite、TypeScript、TanStack Query 和 Recharts。`useFilters`、`useView` 将总览筛选和视图写入 URL。命令对比、提示词对比和浏览器活动分别请求独立接口。

Go 的英文消息表位于 `rules/en.json`，网页通过 `web/src/i18n.ts` 切换标签。需要本地化的诊断接口按请求选择语言。缓存和外部脚本应使用稳定的诊断 ID 与字段名。

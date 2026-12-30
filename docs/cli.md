# 命令与筛选

[返回首页](../README.md) · [数据源](providers.md) · [诊断规则](diagnostics.md) · [导出](exports.md)

直接运行 `cc-insights` 等同于 `cc-insights sum`。查看某条命令的全部选项用 `cc-insights <命令> -h`，加 `--lang en` 可看英文帮助。

## 从问题选命令

下列命令都可以在没有本地会话的机器上运行。

| 目的 | 示例 |
| --- | --- |
| 汇总所有可用渠道 | `cc-insights sum --demo --provider all` |
| 展开诊断依据和建议 | `cc-insights rec --demo --detail` |
| 按原因统计失败 | `cc-insights err --demo -j` |
| 查测试失败的输出 | `cc-insights why --demo --nature test_failure` |
| 看命令族、风险和重复失败 | `cc-insights cmd --demo` |
| 跨渠道对比同类命令 | `cc-insights cmd --demo --compare --family test` |
| 查模型、项目和会话的用量 | `cc-insights tok --demo -m` |
| 核对会话生命周期 | `cc-insights ses --demo --session demo-checkout-0` |
| 查网页访问记录 | `cc-insights net --demo --domain example.org` |
| 打开本地仪表盘 | `cc-insights web --demo` |

`--demo` 使用临时的 Codex 和 Claude Code 日志。普通报告默认展示 Codex，提示词画像默认展示 Claude Code。不能同时指定 `--data`、`--cache`、`--rules`、`--pricing`、`--topic-rules` 或 `--watch`。显式导出的文件会保留。

## 数据与语言

这些全局选项可以放在命令前后。分析、筛选和导出选项放在对应命令后。

| 选项 | 用途 |
| --- | --- |
| `--provider` | 选择[渠道](providers.md)。普通报告默认 `claude`，`all` 合并，`auto` 按目录识别 |
| `--data` | 指定单个渠道的数据根目录。不要与 `--provider all` 同用 |
| `--cache` | 指定缓存根目录，默认 `~/.cc-insights/cache/`，程序会再按渠道分目录 |
| `--rules` | 指定 Bash 命令分类 YAML |
| `--pricing` | 指定模型定价 YAML |
| `--demo` | 使用合成数据 |
| `--lang zh`、`--lang en` | 中文或英文，默认中文。保留原始命令和日志语言 |

## 时间与输出

普通分析命令默认使用 `30d`。`web` 在页面选择日期，导出任务的时间口径见[日报说明](exports.md)。

- `-p` 或 `--preset` 支持 `24h`、`7d`、`30d`、`90d`、`all`。`7d` 从七天前的本地零点算到今天结束，可能覆盖八个日期。`30d`、`90d` 同理。
- 要精确覆盖七个自然日，用 `--start 2026-12-23 --end 2026-12-29`。必须成对提供，含首尾两天，优先于预设。
- `-f` 或 `--format` 选择 `table`、`json`、`markdown`。`-j` 和 `-m` 分别简写后两种。日志写入 stderr，处理 JSON 时请单独读取 stdout。
- `-n` 或 `--limit` 默认 10。`why`、`ses` 还可用 `--samples` 单独控制样例数。`net` 的限制只影响展示记录，不改变汇总。

## 筛选和下钻

| 命令 | 专用选项 |
| --- | --- |
| `rec` | `--detail` 展开解释。`--id` 支持完整 ID、前缀或片段，可能返回多条 |
| `rec --prompts` | 基础画像读取 Claude 格式的项目日志，分析常见指令和协作偏好。`--project`、`--session` 筛选提示词画像。跨渠道统计和导出见[提示词摘要](exports.md#提问摘要) |
| `why` | `--nature`、`--reason`、`--category`、`--tool`、`--model`、`--project`、`--session` 可组合 |
| `ses` | `--project` 匹配路径片段，`--session` 指定会话 |
| `cmd --compare` | `--project`、`--model`、`--family` 缩小对比范围。默认比较所有可用渠道，显式指定单一渠道则只看该渠道 |
| `net` | `--domain` 包含子域名，`--project` 匹配项目目录名 |
| `sum --daily` | `--device`、`--out`、`--rewrite`、`--watch`，详见[导出指南](exports.md) |

交给 AI 分析时，先取少量诊断，再按 ID 和原因取证。以下命令使用同一组演示数据。

```bash
cc-insights rec --demo -n 3 -j
cc-insights rec --demo --id command.repeated_failure -j
cc-insights why --demo --session demo-checkout-0 --reason exit_code_1 -j
```

移除 `--demo` 后请给各步指定相同的渠道和时间范围。`why` 可能返回命令输出片段，发给他人前先检查内容。

## 仪表盘与浏览器活动

`cc-insights web --addr 127.0.0.1:8932` 启动后访问 [总览](http://127.0.0.1:8932/dashboard)。普通模式默认监听 `:8932`，可能允许其他设备访问。演示模式默认只监听本机。`--base` 已注册，但当前页面仍从根路径请求 `/api/` 和 `/static/`，使用反向代理时请同时转发这两个路径。按 Ctrl+C 退出。

- **总览**按项目、工具、模型和原因筛选，查看诊断卡及其下方的失败、命令、用量和会话证据。
- **跨渠道对比**按项目、模型、命令族分组。点击「加载」才会扫描提示词。查看[样本与失败率说明](diagnostics.md)。
- **AI 浏览器**与 `net` 读取 Codex、Claude Code、DSH 的工具事件，不访问个人浏览器历史。导航计尝试次数，包括失败和未知结果。点击、截图、搜索、打开搜索结果、页内查找和抓取分别计数。

独立页面和重复访问只统计可识别的 HTTP(S) 地址，去掉凭据、查询参数和片段后按指纹去重。同渠道中调用 ID 和时间戳都相同的分支事件合并。域名筛选会排除无网址的事件。工具报告成功不保证目标页返回 HTTP 200。

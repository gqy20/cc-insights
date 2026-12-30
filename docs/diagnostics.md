# 如何核对诊断

[返回首页](../README.md) · [命令参考](cli.md) · [数据源](providers.md)

## 一条诊断能说明什么

```bash
cc-insights rec --demo --id command.repeated_failure --detail
cc-insights cmd --demo -j
cc-insights why --demo --session demo-checkout-0 --nature test_failure
```

演示中，`go test ./...` 在 4 秒内失败了 3 次。`why` 里能看到 `TestCheckout` 预期 12.00、实际 10.00。这个差异能证明断言没通过。要判断该改代码还是改测试，还要核对结算规则、测试数据和两次运行之间的改动。

在同一项目、会话、智能体和模型下，同一条命令确认失败至少 3 次就会触发诊断。比较命令时忽略首尾空白。中间可以有成功或其他操作，首末间隔包含等待时间。复合命令按整条比较。`repeated_failures` 仅展示命令名与短指纹，其他字段如 `sample_command` 可能含参数。

## 区分失败、疑似失败与缺失结果

**工具失败率 = 确认失败次数 ÷ 工具调用次数。** 工具失败不等于任务失败，后续重试可能已成功。

- **确认失败**有结构化信号，例如工具错误标志或非零退出码。`err` 汇总原因，`why` 提供保留的样例。
- **疑似失败**只命中错误文本，例如读取日志时出现 `error`。这类结果单列为 `suspect_*`，不增加确认失败次数。
- **缺失结果**表示调用没有配对结果。可能是活动会话尚未写完，先刷新再判断。

`reason` 保留原始原因，`nature` 将每次确认失败归入一种性质。长文本仅查看首尾各 4 KiB，样例数有上限。按性质筛选的样例可能少于聚合计数。

| 排查方向 | `why --nature` 可选值 |
| --- | --- |
| 命令与参数 | `shell_syntax`、`invalid_glob`、`invalid_argument` |
| 环境与资源 | `missing_dependency`、`environment`、`not_found`、`access` |
| 服务与连接 | `network`、`rate_limit`、`timeout` |
| 验证结果 | `test_failure`、`lint_failure` |
| 其他 | `expected_status`、`other` |

`expected_status` 可能是轮询中预期的退出状态，仍保留原始失败记录。判断轮询是否异常时，核对它最终是否成功。

## 复合命令与耗时

- `pwd; rg x` 等简单组合中，能判断最后的搜索决定退出码，且没有错误信号时，`rg` 或 `grep` 返回 1 按无匹配处理。单独搜索要求空输出或只有退出码。
- `swift test | grep failure`、显式 `pipefail`、重定向或无法判断的组合保留原始失败。复合命令失败但无法定位步骤时，工具层记一次失败，命令层为每个不同命令增加 `unattributed_count`，不把每一步都算失败。
- 对运行至少 60 秒且能识别为常驻的前台命令，例如 `pnpm preview`、`npm run dev`、`python -m http.server` 和 `tsc --watch`，保留调用及失败状态。运行时长单列为 `resident_duration_ms`，次数为 `resident_count`，不参与普通工具总耗时、均值、极值和慢调用排名。
- `AskUserQuestion` 等交互工具的长等待归入工作流诊断。单轮耗时还包含工具执行，需结合模型吞吐和首 Token 延迟判断瓶颈。

## 跨渠道比较

`cmd --compare` 在相同项目、模型和命令族内分别统计渠道。报告提供 Wilson 95% 置信区间，调用不足 20 次的分组标为 `low_sample`，不参与最高失败率结论。先核对 `provider_capabilities`、缺失结果和未归因数。即使分组相同，任务难度仍可能不同。

## 读取结构化报告

`rec -j` 的 `recommendations` 可交给脚本或 AI。`--detail` 在人读格式中展开以下信息。

| 字段 | 用途 |
| --- | --- |
| `id`、`category` | 跨语言定位同一条规则，用 `--id` 筛选 |
| `severity`、`confidence` | 分开判断处理优先级与推断可靠性 |
| `summary`、`interpretation` | 发生了什么，可能意味着什么 |
| `trigger`、`evidence` | 指标、阈值、来源、当前值和相关维度 |
| `root_causes`、`examples` | 根因候选和用于核对的样例 |
| `targets`、`actions`、`next_steps` | 对项目说明、hook、MCP、工具或流程的改进建议 |
| `drilldown_commands` | 继续核对的命令。运行前检查渠道、范围和参数 |

## 配置规则

| 规则 | 生效方式 |
| --- | --- |
| Bash 命令族 | `--rules` 优先于 `~/.cc-insights/bash.yml`，再回退到内置规则。规则变化会触发缓存重建 |
| 模型价格 | `--pricing` 优先于 `~/.cc-insights/pricing.yml`，再回退到内置价格 |
| 提问过滤 | `~/.cc-insights/prompts.yml` 整体覆盖内置过滤规则，可丢弃消息或去掉外层包装 |
| 诊断阈值 | `cmd/insights/rules/diagnostics.yml` 描述指标、阈值、来源和解释。实际判断由 Go 代码执行。修改内置说明或判断逻辑后需重新构建 |

内置示例见 [rules 目录](https://github.com/gqy20/cc-insights/tree/main/cmd/insights/rules)。新增诊断的步骤见[贡献指南](../CONTRIBUTING.md)。

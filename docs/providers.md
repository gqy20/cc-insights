# 数据源与 Token 统计

[返回首页](../README.md) · [命令参考](cli.md) · [缺失数据处理](fallbacks.md)

## 选择渠道

普通报告默认读取 Claude Code。`--provider all` 从各自默认目录读取可用渠道，合并结果只在内存中生成。自定义目录请指定单一渠道，或让 `--provider auto` 按目录特征识别。

```bash
cc-insights rec --provider codex -p 7d
cc-insights tok --provider all -p 30d
cc-insights sum --provider auto --data /path/to/agent-home
```

| 渠道 | 默认根目录 | 主要记录和限制 |
| --- | --- | --- |
| Claude Code · `claude` | `~/.claude` | `projects/**/*.jsonl` 记录会话和工具。`history.jsonl` 补充命令，`debug/` 与 `tasks/` 提供运行信号 |
| Codex · `codex` | `~/.codex` | `sessions/`、`archived_sessions/` 中的 JSONL 和压缩归档，`logs_2.sqlite` 补充 hook 追踪 |
| OpenCode · `opencode` | `~/.local/share/opencode` | `opencode.db` 或旧版 `storage/message/`、`storage/part/` |
| pi · `pi` | `~/.pi` | `agent/sessions/**/*.jsonl` 中的回复用量、工具调用和结果 |
| ZCode · `zcode` | `~/.zcode` | 只读查询 `cli/db/db.sqlite` 的消息、工具和模型用量 |
| Qoder · `qoder` | `~/.qoder` | `projects/**/*.jsonl` 提供会话与积分，状态库和运行日志可补充轮次结果、模型别名和上下文窗口 |
| DeepSeek Harness · `dsh` | `~/.dsh` | `sessions/**/session.v4.jsonl.zstd` 记录主会话、子代理及嵌套调用 |

`sum` 中的模型消息、`tok` 中的请求数和[提问摘要](exports.md#提问摘要)统计不同事件。一个请求可以写出多条回复记录。跨日会话也可能出现在多个日期里，统计整段时间的会话数请直接查询该范围。

## 如何理解用量

`tok` 按模型、项目和会话汇总用量。模型输入可能已经包含缓存读取，直接把所有字段相加会重复计算。

| 渠道 | 缓存读字段 | 缓存写字段 | 原始输入包含缓存读 |
| --- | --- | --- | --- |
| Claude Code | `cache_read_input_tokens` | `cache_creation_input_tokens`，含 5 分钟和 1 小时档 | 否 |
| Codex | `cached_input_tokens` | 未提供 | 是 |
| OpenCode | `tokens.cache.read` | `tokens.cache.write` | 否 |
| pi | `usage.cacheRead` | `usage.cacheWrite` | 否 |
| ZCode | `tokens.cache.read` | `tokens.cache.write` | 是 |
| Qoder | 无有效数据 | 无有效数据 | 不适用 |
| DSH | `usage.cacheReadTokens` | 未提供 | 否 |

**缓存读占比** = 缓存读 ÷（未缓存输入 + 缓存读 + 缓存写）。输出 Token 不在分母里。合并报告的缓存写入可能只覆盖部分渠道。检查 `provider_capabilities` 可区分缺失字段与零用量。

**费用是估算值。** 程序按模型和价格规则计算，匹配不到具体模型时可能采用默认价。可用 `--pricing` 覆盖 `~/.cc-insights/pricing.yml` 和内置价格表。Qoder 以积分计量，带 `~` 的数字按上下文占比与窗口大小估算输入，包含多轮重复上下文，不估算输出。

## 哪些记录会去重

- Claude Code 的一次响应可能拆成多行。用量按 `message.id` 去重，无 ID 时按记录统计。
- Codex 同一会话中相邻有效 `token_count` 的正累计值相同，只计一次。单次用量相同但累计值增长的请求仍分别计入。累计值回落或缺失时按单次用量记账。
- DSH 的 `isSeeded` 子会话只统计新增事件。解析器识别带 `inherited: true` 的 `session/end-seed`，缺少标记时可按创建时间判断。父日志删除后，子会话中的继承副本也不会补回。

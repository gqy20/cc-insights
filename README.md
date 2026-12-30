<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/cc-insights-dark.svg" />
    <img src="docs/logo/cc-insights.svg" width="72" alt="" />
  </picture>
</p>

<h1 align="center">cc-insights</h1>

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a> · <a href="https://github.com/gqy20/cc-insights/releases/latest">下载</a> · <a href="CHANGELOG.md">更新日志</a></p>

cc-insights 在本机分析 Claude Code、Codex 等编程助手的会话日志，帮你找出反复失败的命令、耗时最长的工具和消耗 Token 最多的会话。

**同一条命令在 4 秒内失败了 3 次。** 是在等服务就绪，还是在重复跑一个没修好的测试？先看诊断，再查报错。

![Codex 演示数据总览，左侧显示重复失败的命令，右侧显示项目 Token 用量](docs/dashboard.png)

## 安装

从 [GitHub Releases](https://github.com/gqy20/cc-insights/releases/latest) 下载对应版本。解压后把 `cc-insights` 放到 `PATH` 中的目录，无需安装 Go 或 Node.js。

| 系统 | 文件名后缀 |
| --- | --- |
| macOS | Apple Silicon 选 `darwin_arm64.tar.xz`，Intel 选 `darwin_amd64.tar.xz` |
| Linux | `linux_amd64.tar.gz` 或 `linux_arm64.tar.gz` |
| Windows x64 | 直接下载 `windows_amd64.exe` 并改名为 `cc-insights.exe`，或解压 `.zip` |

macOS 和 Linux 也可以用[安装脚本](https://github.com/gqy20/cc-insights/blob/main/install.sh)。脚本校验 SHA-256 后安装到 `~/.local/bin`，不会覆盖已有软链接。可用环境变量 `CC_INSIGHTS_BIN_DIR` 指定其他目录。

```bash
curl -fsSL https://raw.githubusercontent.com/gqy20/cc-insights/main/install.sh -o install-cc-insights.sh
less install-cc-insights.sh
sh install-cc-insights.sh
export PATH="$HOME/.local/bin:$PATH"
```

## 用演示数据查一次失败

```bash
cc-insights rec --demo --id command.repeated_failure
cc-insights cmd --demo
cc-insights why --demo --reason exit_code_1 -n 1
```

1. `rec` 在会话 `demo-checkout-0` 中识别出 3 次重复失败。
2. `cmd` 显示测试命令样例 `go test ./...`。
3. `why` 给出断言失败的证据。先核对结算金额和测试预期，再决定是否重跑。

```text
--- FAIL: TestCheckout expected 12.00, got 10.00 FAIL
```

运行 `cc-insights web --demo`，打开 [本地仪表盘](http://127.0.0.1:8932/dashboard)。`--demo` 在临时目录生成合成日志，不读取你的会话，也不执行示例命令。

## 分析自己的会话

去掉 `--demo` 后默认读取 Claude Code。若演示网页仍在运行，先按 Ctrl+C 释放端口。

```bash
cc-insights rec -p 7d
cc-insights rec --provider codex -p 7d --detail
cc-insights sum --provider all
cc-insights web --provider codex --addr 127.0.0.1:8932
```

`--provider` 可选 `claude`、`codex`、`opencode`、`pi`、`zcode`、`qoder` 和 `dsh`（DeepSeek Harness）。`all` 合并可用渠道。首次读取会建缓存，之后复用未变化的日志。

**分享前检查报告。** 失败样例和导出文件可能包含路径、命令或对话片段。只在本机使用网页时，建议像上面一样绑定 `127.0.0.1`。

## 常用命令

| 想查什么 | 命令 |
| --- | --- |
| 先处理哪些问题，为什么 | `rec` |
| 用量、会话数和工具失败率 | `sum` |
| 失败原因和具体报错 | `err`、`why` |
| 命令风险、重复失败和跨渠道对比 | `cmd`、`cmd --compare` |
| 哪些模型、项目和会话消耗 Token 最多 | `tok` |
| 哪些会话耗时长、失败多 | `ses` |
| 智能体访问了哪些域名 | `net` |
| 交互式图表和诊断明细 | `web` |

用 `cc-insights rec -h` 查看参数。普通分析报告加 `-j` 输出 JSON，加 `-m` 输出 Markdown。加 `--lang en` 切换英文，网页可在右上角切换语言。

## 文档

- [命令与筛选](docs/cli.md) · [诊断与规则](docs/diagnostics.md) · [数据源与 Token 口径](docs/providers.md)
- [日报导出与迁移](docs/exports.md) · [缓存与故障排查](docs/cache.md) · [Web API](docs/api.md)
- [源码构建与贡献](CONTRIBUTING.md) · [路线图](docs/roadmap.md) · [MIT 许可](LICENSE)

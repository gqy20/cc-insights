<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/cc-insights-dark.svg" />
    <img src="docs/logo/cc-insights.svg" width="72" alt="" />
  </picture>
</p>

<h1 align="center">cc-insights</h1>

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong> · <a href="https://github.com/gqy20/cc-insights/releases/latest">Download</a> · <a href="CHANGELOG.md">Changelog</a></p>

cc-insights reads coding agent logs on your machine. Find repeated command failures, slow tools and sessions with high token usage across Claude Code, Codex and five other agents.

**One command failed three times in four seconds.** Was the agent polling a service or rerunning a broken test? Follow the finding back to the error.

![Codex demo showing three failed attempts in one session and token usage for the bookshop project](docs/dashboard-en.png)

## Install

Download a binary from [GitHub Releases](https://github.com/gqy20/cc-insights/releases/latest). Extract it and put `cc-insights` in a directory on your `PATH`. No Go or Node.js installation is required.

| System | File suffix |
| --- | --- |
| macOS | `darwin_arm64.tar.xz` for Apple Silicon or `darwin_amd64.tar.xz` for Intel |
| Linux | `linux_amd64.tar.gz` or `linux_arm64.tar.gz` |
| Windows x64 | Rename the `windows_amd64.exe` download to `cc-insights.exe` or extract the ZIP |

On macOS and Linux, the [installer](https://github.com/gqy20/cc-insights/blob/main/install.sh) verifies the SHA-256 checksum and installs to `~/.local/bin`. It leaves existing symlinks intact. Set `CC_INSIGHTS_BIN_DIR` to change the destination.

```sh
curl -fsSL https://raw.githubusercontent.com/gqy20/cc-insights/main/install.sh -o install-cc-insights.sh
less install-cc-insights.sh
sh install-cc-insights.sh
export PATH="$HOME/.local/bin:$PATH"
```

## Trace a failure with demo data

```sh
cc-insights rec --demo --lang en --id command.repeated_failure
cc-insights cmd --demo --lang en
cc-insights why --demo --lang en --reason exit_code_1 -n 1
```

1. `rec` flags three failures in session `demo-checkout-0`.
2. `cmd` shows the sample test command, `go test ./...`.
3. `why` shows the failed assertion. Check the checkout total and the test expectation before running it again.

```text
--- FAIL: TestCheckout expected 12.00, got 10.00 FAIL
```

Run `cc-insights web --demo --lang en` and open the [local dashboard](http://127.0.0.1:8932/dashboard). Demo mode generates temporary logs. It never reads your session history or runs the recorded commands.

## Analyze your own sessions

Omit `--demo` to read local logs. The default provider is Claude Code. If the demo server is still running, press Ctrl+C to free the port first.

```sh
cc-insights rec --lang en -p 7d
cc-insights rec --lang en --provider codex -p 7d --detail
cc-insights sum --lang en --provider all
cc-insights web --lang en --provider codex --addr 127.0.0.1:8932
```

Use `--provider` with `claude`, `codex`, `opencode`, `pi`, `zcode`, `qoder` or `dsh` (DeepSeek Harness). Use `all` to combine available sources. The first scan builds a local cache. Later scans reuse unchanged logs.

**Review reports before sharing.** Samples and exports can contain paths, commands or conversation excerpts. Bind the dashboard to `127.0.0.1` for local access.

## Commands

| Question | Command |
| --- | --- |
| What should I investigate first, and why? | `rec` |
| How many sessions did I run? How often did tools fail? | `sum` |
| What failed, and what did the error say? | `err`, `why` |
| Which commands are risky or failing repeatedly? How do agents compare? | `cmd`, `cmd --compare` |
| Which models, projects and sessions used the most tokens? | `tok` |
| Which sessions ran long or had frequent failures? | `ses` |
| Which domains did my agents visit? | `net` |
| Can I filter charts and inspect findings interactively? | `web` |

Run `cc-insights rec --lang en -h` for options. Standard reports accept `-j` for JSON or `-m` for Markdown. The CLI defaults to Chinese. The dashboard has a language switch in the header.

## Documentation

The guides below are in Chinese. To build from source with Go 1.26.4+, Node.js and pnpm, run `make build` in the repository root.

- [CLI and filters](docs/cli.md) · [Diagnostics](docs/diagnostics.md) · [Providers and token accounting](docs/providers.md)
- [Exports and migration](docs/exports.md) · [Cache and troubleshooting](docs/cache.md) · [Web API](docs/api.md)
- [Build and contribute](CONTRIBUTING.md) · [Roadmap](docs/roadmap.md) · [MIT license](LICENSE)

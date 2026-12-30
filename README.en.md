# cc-insights

[简体中文](README.md) · **English** · [Downloads](https://github.com/gqy20/cc-insights/releases)

Find out why a coding agent keeps retrying a command, which sessions consume the most tokens, and how much time goes to tests, tools or long-running servers. cc-insights reads local agent logs and explains each finding with evidence, possible causes and commands for a closer look.

## Try it without sharing logs

With v0.2.1 or later, run the following commands from any directory.

```sh
cc-insights rec --demo --lang en --id command.repeated_failure --detail
cc-insights cmd --demo --lang en
cc-insights why --demo --lang en --reason exit_code_1
cc-insights web --demo --lang en
```

The synthetic checkout session has three failed runs of `go test ./...` over four seconds. Look at the first error. The checkout test expected 12.00 and received 10.00. A later search found no matches, and a preview server ran for 15 minutes. The server's lifetime is tracked separately from normal tool latency. A repeated command is a reason to investigate, not proof of a loop.

Demo mode creates temporary Codex and Claude Code histories and runs the normal parsers. It never executes the recorded commands. Use `--provider claude` or `--provider all` to change the sample. Data, cache, pricing and rule overrides cannot be combined with the demo. Explicit export destinations still write files. Close the server with Ctrl+C to remove its temporary directory.

## Install

Download the matching archive from [GitHub Releases](https://github.com/gqy20/cc-insights/releases/latest). Compare its SHA-256 hash with the entry in `checksums.txt`. Extract the executable into a directory on your PATH.

| System | Architecture | Package |
| --- | --- | --- |
| macOS | Apple Silicon / Intel | `darwin_arm64.tar.xz` / `darwin_amd64.tar.xz` |
| Linux | ARM64 / x86-64 | `linux_arm64.tar.gz` / `linux_amd64.tar.gz` |
| Windows | x86-64 | `windows_amd64.zip` or `.exe` |

On macOS and Linux you can also review and run the installer. It selects the published archive from the checksum list, verifies it and installs to `~/.local/bin`. It refuses to overwrite a symlink. Set `CC_INSIGHTS_BIN_DIR` to choose another directory.

```sh
curl -fsSL https://raw.githubusercontent.com/gqy20/cc-insights/main/install.sh -o install-cc-insights.sh
less install-cc-insights.sh
sh install-cc-insights.sh
export PATH="$HOME/.local/bin:$PATH"
cc-insights --lang en --help
```

To build from this checkout, use Go 1.26.4+, Node.js and pnpm. Run `make build` and use `./cc-insights`. The dashboard is embedded in the executable.

## Diagnose your own sessions

Remove `--demo` only when you want to read your own logs. The default source is Claude Code. Use `--provider codex` for Codex or `--provider all` for a combined report.

```sh
cc-insights rec --lang en --provider all -p 7d -n 5
cc-insights err --lang en --provider codex -p 30d
cc-insights why --lang en --provider codex --nature test_failure -n 3
cc-insights tok --lang en --provider all -p 30d -j
cc-insights web --lang en --provider codex --addr 127.0.0.1:8932
```

Open [the dashboard](http://127.0.0.1:8932/dashboard) and use the header to switch languages. The CLI defaults to Chinese. Pass `--lang en` before or after the command. JSON keys, diagnostic IDs, commands, project names and original log excerpts stay in their original form.

| Command | What it shows |
| --- | --- |
| `sum` | Usage, active projects and models |
| `rec` | Findings and suggested actions. Use `--detail` for triggers and evidence |
| `err` / `why` | Confirmed and suspected failures, then filtered examples |
| `cmd` | Command families, risky operations and repeated failures. Add `--compare` for provider comparisons |
| `tok` | Token usage, cache statistics and estimated costs |
| `ses` | Long sessions, failures, plans and hooks |
| `net` | Browser and network tools recorded by agents, not personal browser history |
| `web` | Local dashboard with overview, comparisons and browser activity |

Use `-p 24h|7d|30d|90d|all` or `--start YYYY-MM-DD --end YYYY-MM-DD`. Use `-j` for JSON, `-m` for Markdown and `-h` for command help.

## Sources and limitations

| Provider | Default directory |
| --- | --- |
| Claude Code (`claude`) | `~/.claude` |
| Codex (`codex`) | `~/.codex` |
| OpenCode (`opencode`) | `~/.local/share/opencode` |
| pi (`pi`) | `~/.pi` |
| ZCode (`zcode`) | `~/.zcode` |
| Qoder (`qoder`) | `~/.qoder` |
| DeepSeek Harness (`dsh`) | `~/.dsh` |

Use `--data` for a custom single-provider directory. Cache files live under `~/.cc-insights/cache/`. A provider may omit cache writes or tool outcomes. Text-only suspected failures are excluded from the confirmed rate. Qoder reports credits and estimated input tokens. Costs are estimates, not invoices.

**Privacy.** Reports may contain paths, commands and excerpts. Review them before sharing. Keep the web server on loopback for private data. For bug reports, use synthetic logs whenever possible.

**Upgrading.** Cache 4.42 rebuilds from source logs on first use. Keep the originals. The daily usage export uses the machine's local calendar. When migrating an old digest, use a new `--out` file, keep the device name and verify coverage before replacing anything. Never use `--rewrite` on your only historical copy. Prompt summaries use Beijing time (UTC+8).

[MIT license](LICENSE) · [Report an issue](https://github.com/gqy20/cc-insights/issues)

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Command 描述一个 CLI 子命令的声明与执行。
// Name/Short/Long/Examples 构成帮助文本的单一事实源；
// Flags 注册该命令支持的 flag（经 fs.VisitAll 即为该命令的参数列表）；
// Run 自包含数据准备、构建与输出。
type Command struct {
	Name     string
	Short    string
	Long     string
	Examples []string
	Flags    func(*flag.FlagSet, *cliOptions)
	Run      func(opts cliOptions) error
}

// errHelp 表示帮助文本已打印，runCLI 应静默退出（退出码 0）。
var errHelp = errors.New("help shown")

var commands = []*Command{cmdSum, cmdErr, cmdWhy, cmdTok, cmdCmd, cmdSes, cmdRec, cmdNet, cmdWeb}

func lookupCommand(name string) *Command {
	for _, c := range commands {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// registerCommonAnalysisFlags 注册所有分析命令共用的 flag（时间范围与输出）。
// -j/-m 也在此注册（写入 opts.jsonOut/markdownOut，由 parseCLIOptions 后处理为 Format）。
func registerCommonAnalysisFlags(fs *flag.FlagSet, opts *cliOptions) {
	fs.StringVar(&opts.Preset, "preset", opts.Preset, "时间范围: 24h|7d|30d|90d|all")
	fs.StringVar(&opts.Preset, "p", opts.Preset, "时间范围（同 --preset）: 24h|7d|30d|90d|all")
	fs.StringVar(&opts.Start, "start", "", "自定义开始日期 YYYY-MM-DD")
	fs.StringVar(&opts.End, "end", "", "自定义结束日期 YYYY-MM-DD")
	fs.StringVar(&opts.Format, "format", opts.Format, "输出格式: table|json|markdown")
	fs.StringVar(&opts.Format, "f", opts.Format, "输出格式（同 --format）: table|json|markdown")
	fs.IntVar(&opts.Limit, "limit", opts.Limit, "Top N 结果数量")
	fs.IntVar(&opts.Limit, "n", opts.Limit, "Top N 结果数量（同 --limit；why/ses 下兼作样例数）")
	fs.BoolVar(&opts.jsonOut, "j", false, "输出 JSON（等价 --format=json）")
	fs.BoolVar(&opts.markdownOut, "m", false, "输出 Markdown（等价 --format=markdown）")
}

// fastRun 是 err/why/tok/cmd/ses 共用的执行模板：
// 复用缓存快照的数据准备（轻量路径）+ 命令特定的构建闭包。
func fastRun(build func(*DashboardData, cliOptions) error) func(cliOptions) error {
	return func(opts cliOptions) error {
		tf, preset, err := timeFilterFromCLIOptions(opts)
		if err != nil {
			return err
		}
		cache, err := prepareCLIDataForRecommendations()
		if err != nil {
			return err
		}
		defer CloseLogger()
		data, _, err := buildRecommendationDashboardDataWithCache(cache, tf, preset)
		if err != nil {
			return err
		}
		return build(data, opts)
	}
}

var cmdSum = &Command{
	Name:     "sum",
	Short:    "全局使用概览",
	Long:     "汇总时间范围内的消息数、会话数、命令数、工具调用、Token 消耗、失败率以及主要项目/模型，作为整体用法的入口快照。",
	Examples: []string{"cc-insights", "cc-insights sum -p 30d -j", "cc-insights sum --daily --provider all --out digest.jsonl --watch 5m"},
	Flags: func(fs *flag.FlagSet, opts *cliOptions) {
		registerCommonAnalysisFlags(fs, opts)
		fs.BoolVar(&opts.Daily, "daily", false, "按设备本地自然日输出消耗 JSONL（旧口径首次迁移请用 --out 新文件）")
		fs.StringVar(&opts.Device, "device", "", "daily 导出的设备名（默认 hostname），多设备合并时区分来源")
		fs.StringVar(&opts.Out, "out", "", "daily 导出路径（默认 ~/.cc-insights/digest/daily-<device>.jsonl；传 - 输出到 stdout；原子写）")
		fs.BoolVar(&opts.Rewrite, "rewrite", false, "daily 全量快照重写：以当前源数据为准、清掉源数据已消失的旧行（默认按键合并，旧行保留）")
		fs.DurationVar(&opts.Watch, "watch", 0, "周期刷新间隔（如 5m/30s；增量缓存下每次刷新秒级，0=单次导出）")
	},
	Run: func(opts cliOptions) error {
		if opts.Daily {
			if err := InitLogger(filepath.Join(filepath.Dir(cfg.CacheDir), "logs")); err != nil {
				return fmt.Errorf(tr("日志初始化失败: %w"), err)
			}
			defer CloseLogger()
			return runDailyDigest(opts)
		}
		tf, preset, err := timeFilterFromCLIOptions(opts)
		if err != nil {
			return err
		}
		cache, err := prepareCLIData()
		if err != nil {
			return err
		}
		defer CloseLogger()
		data, _, err := buildDashboardDataWithCache(cache, tf, preset)
		if err != nil {
			return err
		}
		return outputCLI(buildCLISummary(data), opts.Format, os.Stdout)
	},
}

var cmdErr = &Command{
	Name:     "err",
	Short:    "失败原因聚合统计",
	Long:     "按 reason、工具×原因、模型×工具等维度聚合失败，给出失败率与排行。回答「失败了多少、按什么分布、哪些组合最容易失败」。",
	Examples: []string{"cc-insights err -p 7d -j"},
	Flags:    registerCommonAnalysisFlags,
	Run: fastRun(func(data *DashboardData, opts cliOptions) error {
		return outputCLI(buildCLIFailureReport(data, opts.Limit), opts.Format, os.Stdout)
	}),
}

var cmdWhy = &Command{
	Name:  "why",
	Short: "失败样例下钻（可过滤）",
	Long:  "按 nature/reason/category/tool/model/project/session 过滤，返回具体的失败样例（含内容预览）与命中统计，-n/--samples 控制样例数。回答「给我看具体的失败长什么样」。",
	Examples: []string{
		"cc-insights why -p 7d --reason suspect_error_text -n 20 -j",
		"cc-insights why --tool Bash --model sonnet",
	},
	Flags: func(fs *flag.FlagSet, opts *cliOptions) {
		registerCommonAnalysisFlags(fs, opts)
		fs.IntVar(&opts.Samples, "samples", opts.Samples, "失败样例数量")
		fs.StringVar(&opts.Nature, "nature", "", "按失败性质过滤，如 invalid_glob、test_failure、network")
		fs.StringVar(&opts.Reason, "reason", "", "按失败 reason 过滤")
		fs.StringVar(&opts.Category, "category", "", "按失败 category 过滤")
		fs.StringVar(&opts.Tool, "tool", "", "按工具名过滤")
		fs.StringVar(&opts.Model, "model", "", "按模型名过滤")
		fs.StringVar(&opts.Project, "project", "", "按项目路径片段过滤")
		fs.StringVar(&opts.Session, "session", "", "按 session_id 过滤")
	},
	Run: fastRun(func(data *DashboardData, opts cliOptions) error {
		return outputCLI(buildCLIInspectFailuresReport(data, opts), opts.Format, os.Stdout)
	}),
}

var cmdTok = &Command{
	Name:     "tok",
	Short:    "Token 与成本分布",
	Long:     "按模型、项目、会话拆解 Token 消耗与成本，定位最烧 Token 的维度。",
	Examples: []string{"cc-insights tok -p 30d -j"},
	Flags:    registerCommonAnalysisFlags,
	Run: fastRun(func(data *DashboardData, opts cliOptions) error {
		return outputCLI(buildCLICostReport(data, opts.Limit), opts.Format, os.Stdout)
	}),
}

var cmdCmd = &Command{
	Name:  "cmd",
	Short: "Bash 命令族与高风险命令",
	Long:  "按命令族（family）和具体命令统计调用，识别高风险命令；支持多段 &&/; 链式命令的独立统计与逐段风险检测。--compare 时跨渠道按 项目 × 模型 × 命令族 分层对比确认失败率（保留 provider 身份，项目路径与模型名归一）。",
	Examples: []string{
		"cc-insights cmd -p 30d -j",
		"cc-insights cmd -p 30d --compare --project cc-insights --model claude-sonnet-4-5 -j",
	},
	Flags: func(fs *flag.FlagSet, opts *cliOptions) {
		registerCommonAnalysisFlags(fs, opts)
		fs.BoolVar(&opts.Compare, "compare", false, "跨渠道分层对比命令失败率（provider × 项目 × 模型 × 命令族）")
		fs.StringVar(&opts.Project, "project", "", "按项目路径片段过滤（配合 --compare）")
		fs.StringVar(&opts.Model, "model", "", "按模型名片段过滤（配合 --compare）")
		fs.StringVar(&opts.Family, "family", "", "按命令族过滤（配合 --compare）")
	},
	Run: func(opts cliOptions) error {
		if opts.Compare {
			return runCommandCompare(opts)
		}
		if opts.Project != "" || opts.Model != "" || opts.Family != "" {
			return fmt.Errorf("%s", tr("--project/--model/--family 需要配合 --compare 使用"))
		}
		return fastRun(func(data *DashboardData, opts cliOptions) error {
			return outputCLI(buildCLICommandReport(data, opts.Limit), opts.Format, os.Stdout)
		})(opts)
	},
}

var cmdSes = &Command{
	Name:  "ses",
	Short: "会话生命周期",
	Long:  "会话维度下钻：长会话、高失败会话、Plan/Task 信号、队列操作等。可按 session/project 过滤聚焦具体会话。",
	Examples: []string{
		"cc-insights ses -p 30d -j",
		"cc-insights ses --session SESSION_ID",
	},
	Flags: func(fs *flag.FlagSet, opts *cliOptions) {
		registerCommonAnalysisFlags(fs, opts)
		fs.IntVar(&opts.Samples, "samples", opts.Samples, "失败样例数量")
		fs.StringVar(&opts.Project, "project", "", "按项目路径片段过滤")
		fs.StringVar(&opts.Session, "session", "", "按 session_id 过滤")
	},
	Run: fastRun(func(data *DashboardData, opts cliOptions) error {
		return outputCLI(buildCLISessionReport(data, opts), opts.Format, os.Stdout)
	}),
}

var cmdRec = &Command{
	Name:  "rec",
	Short: "诊断建议与优化方向",
	Long:  "基于证据的诊断：触发条件、根因候选、建议动作和下钻命令。--detail 展开触发条件/根因/优化目标；--id 查看单条诊断；--prompts 分析用户提示词画像与协作偏好。",
	Examples: []string{
		"cc-insights rec -p 30d --detail",
		"cc-insights rec -p 30d --prompts",
		"cc-insights rec --prompts --prompt-stats --device demo --provider all --preset 7d",
		"cc-insights rec --prompts --prompt-details --provider claude --start 2026-01-02 --end 2026-01-02",
		"cc-insights rec --id performance.slowest_call -j",
	},
	Flags: func(fs *flag.FlagSet, opts *cliOptions) {
		registerCommonAnalysisFlags(fs, opts)
		fs.StringVar(&opts.ID, "id", "", "按诊断 ID 过滤")
		fs.BoolVar(&opts.Detail, "detail", false, "展开诊断触发条件、根因候选和优化目标")
		fs.BoolVar(&opts.PromptStats, "prompt-stats", false, "配合 --prompts --device：导出北京时间每日提问摘要 JSON")
		fs.BoolVar(&opts.PromptDetails, "prompt-details", false, "配合 --prompts --provider --start --end：本机查看去重提问 JSONL")
		fs.StringVar(&opts.Device, "device", "", "提问摘要的设备别名")
		fs.BoolVar(&opts.PromptContext, "context", false, "提问明细附上上一条助手回复末尾")
		fs.StringVar(&opts.PromptKind, "kind", "", "按提问类型筛选明细")
		fs.StringVar(&opts.TopicRules, "topic-rules", "", "提问摘要或明细的可选主题规则 JSON 文件")
		fs.StringVar(&opts.PromptTopic, "topic", "", "按主题筛选明细")
		fs.BoolVar(&opts.InferredOnly, "inferred-only", false, "明细仅显示从同会话推断主题的提问")
		fs.BoolVar(&opts.Prompts, "prompts", false, "分析用户输入提示词画像")
		fs.StringVar(&opts.Project, "project", "", "按项目路径片段过滤（配合 --prompts）")
		fs.StringVar(&opts.Session, "session", "", "按 session_id 过滤（配合 --prompts）")
		fs.StringVar(&opts.Export, "export", "", "配合 --prompts：把全部 provider 的人类消息导出为 JSONL（- 输出到 stdout）")
		fs.BoolVar(&opts.Daily, "daily", false, "配合 --prompts：统计每天各 agent 工具的提示词数量（天×渠道表）")
	},
	Run: func(opts cliOptions) error {
		if opts.PromptStats || opts.PromptDetails || opts.PromptContext || opts.PromptKind != "" || opts.TopicRules != "" || opts.PromptTopic != "" || opts.InferredOnly || opts.Device != "" {
			return runPromptExport(os.Stdout, opts)
		}
		tf, preset, err := timeFilterFromCLIOptions(opts)
		if err != nil {
			return err
		}
		startedAt := time.Now()
		if opts.Prompts && (opts.Export != "" || opts.Daily) {
			if !opts.TimeRangeExplicit {
				tf = TimeFilter{} // 导出/统计默认全量：数据集不该被默认 30d 截断
			}
			return exportHumanMessages(opts.Config, tf, opts)
		}
		prepareStartedAt := time.Now()
		cache, err := prepareCLIDataForRecommendations()
		if err != nil {
			return err
		}
		prepareDuration := time.Since(prepareStartedAt)
		defer CloseLogger()
		if opts.Prompts {
			reportStartedAt := time.Now()
			report, err := buildCLIPromptReport(tf, preset, opts)
			if err != nil {
				return err
			}
			report.Runtime = &cliRuntimeInfo{
				Source:                   "raw-jsonl",
				PrepareDurationMs:        prepareDuration.Milliseconds(),
				RecommendationDurationMs: time.Since(reportStartedAt).Milliseconds(),
				TotalDurationMs:          time.Since(startedAt).Milliseconds(),
			}
			return outputCLI(report, opts.Format, os.Stdout)
		}
		dataStartedAt := time.Now()
		data, source, err := buildRecommendationDashboardDataWithCache(cache, tf, preset)
		if err != nil {
			return err
		}
		dataDuration := time.Since(dataStartedAt)
		reportStartedAt := time.Now()
		report := buildCLIRecommendationReport(data, opts)
		recommendationDuration := time.Since(reportStartedAt)
		report.Runtime = &cliRuntimeInfo{
			Source:                   source,
			PrepareDurationMs:        prepareDuration.Milliseconds(),
			DataDurationMs:           dataDuration.Milliseconds(),
			RecommendationDurationMs: recommendationDuration.Milliseconds(),
			TotalDurationMs:          time.Since(startedAt).Milliseconds(),
		}
		return outputCLI(report, opts.Format, os.Stdout)
	},
}

var cmdWeb = &Command{
	Name:  "web",
	Short: "启动本地 Dashboard",
	Long: "启动 Web 仪表盘，统一时间范围驱动概览/失败/命令/Token/工具/会话分析。\n\n" +
		"交互能力：\n" +
		"  · 按模型、项目、会话、失败原因、工具筛选\n" +
		"  · 点击模型柱状图下钻到该模型的命令、文件操作、Agent、会话数据\n" +
		"  · 时间轴滑动窗口、诊断建议联动下钻条件\n\n" +
		"默认监听 :8932，启动后访问 /dashboard。",
	Examples: []string{"cc-insights web --addr :8932"},
	Flags: func(fs *flag.FlagSet, opts *cliOptions) {
		registerServerFlags(fs, &opts.Config) // web 专属：--addr/--base
	},
	Run: func(opts cliOptions) error {
		return runWebServer()
	},
}

// configFlagSet 构造一个仅注册 Config flag 的 FlagSet，供全局帮助复用。
func configFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	var c Config
	registerConfigFlags(fs, &c)
	return fs
}

func printGlobalHelp(w io.Writer) {
	fmt.Fprintln(w, tr(`cc-insights 分析 Claude Code 的使用数据，把历史会话整理成可解释的证据、判断和改进方向。

用法:
  cc-insights [命令] [参数]
  cc-insights <命令> -h    查看该命令的参数与示例
  不带命令等价于 cc-insights sum

命令:`))
	for _, c := range commands {
		fmt.Fprintf(w, "  %-5s %s\n", c.Name, tr(c.Short))
	}
	if cfg.Language != "en" {
		fmt.Fprintln(w, "\n试用合成数据：cc-insights rec --demo --detail")
	}
	fmt.Fprintln(w, tr(`
我想看…
  · 整体用法快照              → sum
  · 失败多少、最常见原因      → err
  · 具体某个失败长什么样      → why
  · 哪个模型/项目最烧 Token   → tok
  · 哪些命令用得多、有风险    → cmd
  · 哪些会话太长/失败多       → ses
  · AI 浏览器导航和联网记录    → net
  · 怎么改 CLAUDE.md/hooks   → rec
  · 交互式看图、按模型下钻    → web

全局参数（所有命令通用）:`))
	writeFlagSetHelp(w, configFlagSet())
}

func printCommandHelp(cmd *Command, fs *flag.FlagSet, w io.Writer) {
	fmt.Fprintf(w, "cc-insights %s — %s\n\n", cmd.Name, tr(cmd.Short))
	if cmd.Long != "" {
		fmt.Fprintln(w, tr(cmd.Long))
		fmt.Fprintln(w)
	}
	if len(cmd.Examples) > 0 {
		fmt.Fprintln(w, tr("示例:"))
		for _, ex := range cmd.Examples {
			fmt.Fprintf(w, "  %s\n", ex)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, tr("参数:"))
	writeFlagSetHelp(w, fs)
}

// writeFlagSetHelp 按 flag 名字典序输出 flag 及其说明。
func writeFlagSetHelp(w io.Writer, fs *flag.FlagSet) {
	fs.VisitAll(func(f *flag.Flag) {
		prefix := "-"
		if len(f.Name) > 1 {
			prefix = "--"
		}
		fmt.Fprintf(w, "  %-16s %s\n", prefix+f.Name, tr(f.Usage))
	})
}

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type cliOptions struct {
	Domain string
	Nature string
	Config
	Preset   string
	Start    string
	End      string
	Format   string
	Limit    int
	Samples  int
	Reason   string
	Category string
	Tool     string
	Model    string
	Project  string
	Session  string
	Family   string
	Compare  bool
	ID       string
	Detail   bool
	Prompts  bool
	Export   string // --export：配合 --prompts 导出人类消息 JSONL

	PromptStats, PromptDetails, PromptContext, InferredOnly bool
	PromptKind, TopicRules, PromptTopic                     string

	Daily   bool          // sum --daily：每日×渠道消耗 JSONL 导出
	Device  string        // --device：导出设备名（默认 hostname）
	Rewrite bool          // --rewrite：daily 全量快照重写（默认按键合并，旧行保留）
	Out     string        // --out：导出文件路径（默认 stdout）
	Watch   time.Duration // --watch：周期刷新间隔（0=单次）

	jsonOut     bool // -j：输出 JSON（仅分析命令注册）
	markdownOut bool // -m：输出 Markdown（仅分析命令注册）
}

type resolvedCommand struct {
	Name string
	Args []string
}

type cliSummary struct {
	Provider        string        `json:"provider"`
	TimeRange       TimeRangeInfo `json:"time_range"`
	Messages        int           `json:"messages"`
	Sessions        int           `json:"sessions"`
	Commands        int           `json:"commands"`
	Tools           int           `json:"tools"`
	ToolFailureRate float64       `json:"tool_failure_rate"`
	Tokens          int           `json:"tokens"`
	Credits         float64       `json:"credits,omitempty"`
	TopProject      string        `json:"top_project"`
	TopModel        string        `json:"top_model"`
	Insights        []string      `json:"insights"`
}

type cliFailureReport struct {
	ByNature          []nameCount             `json:"by_nature,omitempty"`
	Provider          string                  `json:"provider"`
	TimeRange         TimeRangeInfo           `json:"time_range"`
	TotalCalls        int                     `json:"total_calls"`
	TotalFailures     int                     `json:"total_failures"`
	TotalSuspected    int                     `json:"total_suspected"`
	MissingResults    int                     `json:"missing_results"`
	FailureRate       float64                 `json:"failure_rate"`
	ByReason          []FailureReasonStat     `json:"by_reason"`
	SuspectedByReason []FailureReasonStat     `json:"suspected_by_reason,omitempty"`
	ByToolReason      []FailureToolReasonStat `json:"by_tool_reason"`
	ByModelTool       []ToolModelStatItem     `json:"by_model_tool"`
	Insights          []string                `json:"insights"`
}

type cliCostReport struct {
	Provider     string                `json:"provider"`
	TimeRange    TimeRangeInfo         `json:"time_range"`
	Totals       TokenUsageBreakdown   `json:"totals"`
	Context      *ContextAnalysisData  `json:"context,omitempty"`
	ByModel      []CostModelStat       `json:"by_model"`
	ByProject    []CostProjectStat     `json:"by_project"`
	BySession    []CostSessionStat     `json:"by_session"`
	Capabilities *ProviderCapabilities `json:"provider_capabilities,omitempty"`
	Insights     []string              `json:"insights"`
}

type cliCommandReport struct {
	RepeatedFailures []RepeatedCommandFailure `json:"repeated_failures,omitempty"`
	Provider         string                   `json:"provider"`
	TimeRange        TimeRangeInfo            `json:"time_range"`
	TotalCommands    int                      `json:"total_commands"`
	TotalCalls       int                      `json:"total_calls"`
	ByFamily         []BashCommandFamilyStat  `json:"by_family"`
	ByCommand        []BashCommandStat        `json:"by_command"`
	RiskyCommands    []BashCommandStat        `json:"risky_commands"`
	Insights         []string                 `json:"insights"`
}

type cliRecommendationReport struct {
	Provider        string              `json:"provider"`
	TimeRange       TimeRangeInfo       `json:"time_range"`
	TotalFindings   int                 `json:"total_findings"`
	ByCategory      []nameCount         `json:"by_category"`
	Recommendations []diagnosticFinding `json:"recommendations"`
	Runtime         *cliRuntimeInfo     `json:"runtime,omitempty"`
	Detail          bool                `json:"detail"`
	FilterID        string              `json:"filter_id,omitempty"`
	Insights        []string            `json:"insights"`
}

type cliSessionReport struct {
	Provider           string                 `json:"provider"`
	TimeRange          TimeRangeInfo          `json:"time_range"`
	TotalSessions      int                    `json:"total_sessions"`
	LongRunning        []SessionAnalysisItem  `json:"long_running"`
	TopFailures        []SessionAnalysisItem  `json:"top_failures"`
	SessionDiagnostics []cliSessionDiagnostic `json:"session_diagnostics,omitempty"`
	Outcomes           []SessionOutcomeStat   `json:"outcomes"`
	QueueOperations    []QueueOperationStat   `json:"queue_operations"`
	PlanLifecycle      PlanLifecycleData      `json:"plan_lifecycle"`
	ReminderSummary    ReminderSummaryData    `json:"reminder_summary"`
	TopTaskSessions    []ReminderSessionItem  `json:"top_task_sessions"`
	TopTodoSessions    []ReminderSessionItem  `json:"top_todo_sessions"`
	FailureSamples     []ToolFailureSample    `json:"failure_samples"`
	Hooks              []HookStatItem         `json:"hooks"`
	SessionHooks       []SessionHookStat      `json:"session_hooks,omitempty"`
	Filter             cliSessionReportFilter `json:"filter"`
	Insights           []string               `json:"insights"`
}

type cliSessionDiagnostic struct {
	SessionID        string              `json:"session_id"`
	Project          string              `json:"project,omitempty"`
	DurationMs       int64               `json:"duration_ms,omitempty"`
	ToolCallCount    int                 `json:"tool_call_count,omitempty"`
	ToolFailureCount int                 `json:"tool_failure_count,omitempty"`
	FailureRate      float64             `json:"failure_rate,omitempty"`
	TotalTokens      int                 `json:"total_tokens,omitempty"`
	PrimaryModel     string              `json:"primary_model,omitempty"`
	Reasons          []nameCount         `json:"top_reasons,omitempty"`
	Tools            []nameCount         `json:"top_tools,omitempty"`
	SlowestCall      *ToolSlowCallItem   `json:"slowest_call,omitempty"`
	Signals          []string            `json:"signals,omitempty"`
	NextSteps        []diagnosticCommand `json:"next_steps,omitempty"`
}

type cliSessionReportFilter struct {
	Session string `json:"session,omitempty"`
	Project string `json:"project,omitempty"`
}

type cliRuntimeInfo struct {
	Source                   string `json:"source"`
	PrepareDurationMs        int64  `json:"prepare_duration_ms"`
	DataDurationMs           int64  `json:"data_duration_ms"`
	RecommendationDurationMs int64  `json:"recommendation_duration_ms"`
	TotalDurationMs          int64  `json:"total_duration_ms"`
}

type diagnosticFinding struct {
	ID             string                `json:"id"`
	Category       string                `json:"category"`
	Severity       string                `json:"severity"`
	Title          string                `json:"title"`
	Summary        string                `json:"summary"`
	Evidence       []diagnosticEvidence  `json:"evidence"`
	Trigger        *diagnosticTrigger    `json:"trigger,omitempty"`
	RootCauses     []diagnosticRootCause `json:"root_causes,omitempty"`
	Targets        []string              `json:"targets,omitempty"`
	Examples       []diagnosticExample   `json:"examples,omitempty"`
	Actions        []diagnosticAction    `json:"actions,omitempty"`
	Interpretation string                `json:"interpretation"`
	NextSteps      []string              `json:"next_steps"`
	Drilldowns     []diagnosticCommand   `json:"drilldown_commands,omitempty"`
	Confidence     string                `json:"confidence"`
}

type diagnosticTrigger struct {
	Metric    string `json:"metric"`
	Value     string `json:"value"`
	Threshold string `json:"threshold"`
	Source    string `json:"source"`
	Rationale string `json:"rationale,omitempty"`
}

type diagnosticRootCause struct {
	Type                 string   `json:"type"`
	Confidence           string   `json:"confidence"`
	Summary              string   `json:"summary"`
	Evidence             []string `json:"evidence,omitempty"`
	RecommendationTarget string   `json:"recommendation_target"`
}

type diagnosticExample struct {
	Tool           string `json:"tool"`
	Category       string `json:"category,omitempty"`
	Reason         string `json:"reason,omitempty"`
	Project        string `json:"project,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	Timestamp      string `json:"timestamp,omitempty"`
	ContentPreview string `json:"content_preview,omitempty"`
}

type diagnosticAction struct {
	Target string `json:"target"`
	Action string `json:"action"`
	Why    string `json:"why"`
}

type diagnosticEvidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type diagnosticCommand struct {
	Label   string `json:"label"`
	Command string `json:"command"`
}

func runCLI(args []string) error {
	previousLanguage := cfg.Language
	cfg.Language = "zh"
	defer func() { cfg.Language = previousLanguage }()
	for i, a := range args {
		if (a == "--lang" || a == "-lang") && i+1 < len(args) {
			cfg.Language = args[i+1]
		}
		if strings.HasPrefix(a, "--lang=") || strings.HasPrefix(a, "-lang=") {
			_, cfg.Language, _ = strings.Cut(a, "=")
		}
	}
	if cfg.Language != "en" && cfg.Language != "zh" {
		return fmt.Errorf("--lang must be zh or en")
	}
	helpArgs := args
	if len(args) > 1 && (args[0] == "--lang" || args[0] == "-lang") {
		helpArgs = args[2:]
	} else if len(args) > 0 && (strings.HasPrefix(args[0], "--lang=") || strings.HasPrefix(args[0], "-lang=")) {
		helpArgs = args[1:]
	}
	if len(helpArgs) > 0 && isHelpRequest(helpArgs[0]) {
		printGlobalHelp(os.Stdout)
		return nil
	}

	resolved := resolveCLICommand(args)
	cmd := lookupCommand(resolved.Name)
	if cmd == nil {
		return fmt.Errorf(tr("未知命令 %q，运行 cc-insights help 查看用法"), resolved.Name)
	}

	opts, err := parseCLIOptions(cmd, resolved.Args)
	if err != nil {
		if errors.Is(err, errHelp) {
			return nil
		}
		return err
	}
	if opts.Demo {
		return runDemo(cmd, opts)
	}
	cfg = opts.Config
	return cmd.Run(opts)
}

func isHelpRequest(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

func resolveCLICommand(args []string) resolvedCommand {
	if len(args) == 0 || isHelpRequest(args[0]) {
		return resolvedCommand{Name: "sum", Args: args}
	}
	// 全局 flag 允许出现在命令之前（如 `--provider codex err`）：
	// 用全局 flag 集合消费前缀 flag，剩余第一个非 flag 词作为命令名。
	if !strings.HasPrefix(args[0], "-") {
		return resolvedCommand{Name: args[0], Args: args[1:]}
	}
	fs := flag.NewFlagSet("resolve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerConfigFlags(fs, &Config{})
	if err := fs.Parse(args); err != nil {
		return resolvedCommand{Name: "sum", Args: args}
	}
	remaining := fs.Args()
	if len(remaining) == 0 || lookupCommand(remaining[0]) == nil {
		return resolvedCommand{Name: "sum", Args: args}
	}
	prefixLen := len(args) - len(remaining)
	// 已消费的全局 flag 前缀保留，交给命令自身的 flag 集重新解析
	merged := append(append([]string{}, args[:prefixLen]...), remaining[1:]...)
	return resolvedCommand{Name: remaining[0], Args: merged}
}

func parseCLIOptions(cmd *Command, args []string) (cliOptions, error) {
	opts := cliOptions{
		Config:  defaultConfig(),
		Preset:  "30d",
		Format:  "table",
		Limit:   10,
		Samples: -1,
	}
	fs := flag.NewFlagSet(cmd.Name, flag.ContinueOnError)
	fs.Usage = func() { printCommandHelp(cmd, fs, os.Stdout) }
	fs.SetOutput(os.Stdout)
	if cmd.Name == "rec" {
		// 参数诊断由 main 写 stderr，机器输出不能混入 usage。
		fs.SetOutput(io.Discard)
		fs.Usage = func() {}
	}
	registerConfigFlags(fs, &opts.Config)

	if cmd.Flags != nil {
		cmd.Flags(fs, &opts) // 分析命令注册通用分析 flag（含 -j/-m）；web 注册 --addr/--base
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if cmd.Name == "rec" {
				printCommandHelp(cmd, fs, os.Stdout)
			}
			return opts, errHelp
		}
		return opts, err
	}
	if (cmd.Name == "rec" && opts.Prompts) || cmd.Name == "ses" || cmd.Name == "why" {
		if cmd.Name == "rec" && fs.NArg() != 0 {
			return opts, fmt.Errorf("%s", tr("提示词命令不接受位置参数"))
		}
		var err error
		fs.Visit(func(f *flag.Flag) {
			if (f.Name == "session" || f.Name == "project") && strings.TrimSpace(f.Value.String()) == "" {
				err = fmt.Errorf(tr("--%s 不能为空"), f.Name)
			}
		})
		if err != nil {
			return opts, err
		}
	}
	for _, extra := range fs.Args() {
		if extra == "--demo" || extra == "-demo" || strings.HasPrefix(extra, "--demo=") {
			return opts, fmt.Errorf("--demo must precede positional arguments")
		}
	}
	if opts.Demo {
		var conflict string
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "data", "cache", "rules", "pricing", "topic-rules", "watch":
				conflict = f.Name
			}
		})
		if conflict != "" {
			return opts, fmt.Errorf("--demo cannot be combined with --%s", conflict)
		}
		switch opts.Provider {
		case ProviderAuto:
			opts.Provider = ProviderCodex
		case ProviderAll, ProviderClaude, ProviderCodex:
		default:
			return opts, fmt.Errorf("--demo supports codex, claude or all")
		}
	}
	normalizeParsedConfig(&opts.Config, fs)

	if opts.jsonOut {
		opts.Format = "json"
	}
	if opts.markdownOut {
		opts.Format = "markdown"
	}
	opts.Format = strings.ToLower(strings.TrimSpace(opts.Format))
	if opts.Format == "" {
		opts.Format = "table"
	}
	if opts.Limit <= 0 {
		opts.Limit = 10
	}
	if opts.Samples <= 0 {
		opts.Samples = opts.Limit
	}
	return opts, nil
}

func normalizeParsedConfig(config *Config, fs *flag.FlagSet) {
	if config == nil {
		return
	}
	dataProvided := false
	if fs != nil {
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "data" {
				dataProvided = true
			}
		})
	}
	config.DataDirExplicit = dataProvided
	if fs != nil {
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "provider" {
				config.ProviderExplicit = true
			}
			if f.Name == "p" || f.Name == "preset" || f.Name == "start" || f.Name == "end" {
				config.TimeRangeExplicit = true
			}
		})
	}
	// 各 provider 默认数据目录统一由 configForRequestedProvider 派生，
	// 避免 codex/pi/opencode 只在某一条路径生效。
	if !dataProvided && config.Provider != ProviderAuto && config.Provider != ProviderAll && config.Provider != "" {
		config.DataDir = defaultDataDirForProvider(config.Provider)
	}
	config.Provider = resolveProvider(config.Provider, config.DataDir)
}

func prepareCLIData() (*CacheFile, error) {
	return prepareCLIDataWithCacheRefresh(true)
}

func prepareCLIDataForRecommendations() (*CacheFile, error) {
	return prepareCLIDataWithCacheRefresh(false)
}

func prepareCLIDataWithCacheRefresh(refreshStale bool) (*CacheFile, error) {
	if _, err := os.Stat(cfg.DataDir); os.IsNotExist(err) {
		return nil, fmt.Errorf(tr("数据目录不存在: %s"), cfg.DataDir)
	}
	logDir := filepath.Join(filepath.Dir(cfg.CacheDir), "logs")
	if err := InitLogger(logDir); err != nil {
		return nil, fmt.Errorf(tr("日志初始化失败: %w"), err)
	}
	if !refreshStale {
		if loaded, err := loadReusableCacheSnapshot(); err == nil {
			Info(tr("使用现有缓存快照"), "messages", loaded.TotalMessages, "sessions", loaded.TotalSessions)
			return loaded, nil
		} else {
			Warn(tr("缓存快照不可复用，将刷新缓存"), "error", err.Error())
		}
	}
	cache, err := refreshCacheForConfig(cfg, false)
	if err != nil {
		Warn(tr("缓存初始化失败，将使用实时解析模式"), "error", err.Error())
	}
	return cache, nil
}

func loadReusableCacheSnapshot() (*CacheFile, error) {
	cachePath := cachePathForConfig(cfg)
	if indexedCache(cachePath) {
		cache, err := loadCacheHeader(cachePath)
		if err != nil {
			return nil, err
		}
		builder := CacheBuilder{Provider: cfg.Provider, DataDir: cfg.DataDir, CachePath: cachePath}
		if builder.needsRebuild(cache) {
			return nil, fmt.Errorf("%s", tr("分块缓存已过期"))
		}
		return cache, nil
	}
	if err := waitCacheBuildLockReleased(cachePath); err != nil {
		return nil, err
	}
	cb := &CacheBuilder{Provider: cfg.Provider, DataDir: cfg.DataDir, CachePath: cachePath}
	lastDataMod, modErr := cb.GetLastDataModified()
	diagnostics := diagnosticsCachePath(cachePath)
	if info, err := os.Stat(diagnostics); err == nil && modErr == nil && lastDataMod.After(info.ModTime()) {
		return nil, fmt.Errorf(tr("数据已更新于 %s，快照过期"), lastDataMod.Format("2006-01-02 15:04:05"))
	}
	cache, err := LoadCacheFile(diagnostics)
	if err != nil || cache.DailyRuntime == nil {
		cache, err = LoadCacheFile(cachePath)
	}
	if err != nil {
		return nil, err
	}
	if !cache.currentCalendar() {
		return nil, fmt.Errorf("%s", tr("缓存版本或时区不匹配，需要重建"))
	}
	if cache.Provider != string(resolveProvider(cfg.Provider, cfg.DataDir)) {
		return nil, fmt.Errorf(tr("缓存 provider %s != %s"), cache.Provider, cfg.Provider)
	}
	if cache.DataDir != "" && !sameDataDir(cache.DataDir, cfg.DataDir) {
		return nil, fmt.Errorf(tr("缓存数据目录 %s != %s"), cache.DataDir, cfg.DataDir)
	}
	rulesHash, err := currentBashRulesHash()
	if err != nil {
		return nil, err
	}
	if cache.BashRulesHash != rulesHash {
		return nil, fmt.Errorf("%s", tr("Bash 规则已变更"))
	}
	// 数据有更新时快照即为过期，避免 err/why 等轻量路径在活跃
	// session 期间静默输出旧数据（刷新走文件级增量，代价可控）。
	if modErr == nil && lastDataMod.After(cache.LastUpdate) {
		return nil, fmt.Errorf(tr("数据已更新于 %s，快照过期"), lastDataMod.Format("2006-01-02 15:04:05"))
	}
	return cache, nil
}

func timeFilterFromCLIOptions(opts cliOptions) (TimeFilter, string, error) {
	if opts.Start != "" || opts.End != "" {
		if opts.Start == "" || opts.End == "" {
			return TimeFilter{}, "", fmt.Errorf("%s", tr("--start 和 --end 必须同时提供"))
		}
		tf, err := NewTimeFilterCustom(opts.Start, opts.End)
		return tf, "custom", err
	}
	preset := strings.TrimSpace(opts.Preset)
	if preset == "" {
		preset = "30d"
	}
	if preset == "all" {
		return TimeFilter{Start: nil, End: nil}, preset, nil
	}
	switch RangePreset(preset) {
	case Range24Hours, Range7Days, Range30Days, Range90Days:
	default:
		return TimeFilter{}, "", fmt.Errorf(tr("不支持的 preset %q，支持 24h|7d|30d|90d|all"), preset)
	}
	return NewTimeFilterFromPreset(RangePreset(preset)), preset, nil
}

func buildCLISummary(data *DashboardData) cliSummary {
	totalCommands := 0
	for _, command := range data.Commands {
		totalCommands += command.Count
	}
	totalTools := 0
	if data.ToolAnalysis != nil {
		totalTools = data.ToolAnalysis.TotalCalls
	}
	totalMessages := 0
	totalSessions := 0
	if data.ProjectStats != nil {
		totalMessages = data.ProjectStats.TotalMessages
	}
	if data.SessionAnalysis != nil {
		// Sessions 列表被截到 Top-100，优先用未截断的真实总数。
		totalSessions = data.SessionAnalysis.TotalSessions
		if totalSessions == 0 {
			totalSessions = len(data.SessionAnalysis.Sessions)
		}
	} else if data.Sessions != nil {
		totalSessions = data.Sessions.TotalSessions
	} else if data.ProjectStats != nil {
		totalSessions = data.ProjectStats.TotalSessions
	}
	tokens := 0
	if data.CostAnalysis != nil {
		tokens = data.CostAnalysis.Totals.TotalTokens
	}
	if tokens == 0 {
		for _, model := range data.ModelUsage {
			tokens += model.Tokens
		}
	}
	credits := 0.0
	if data.CostAnalysis != nil {
		credits = data.CostAnalysis.Totals.Credits
	}
	topProject := "-"
	if data.ProjectStats != nil && len(data.ProjectStats.Projects) > 0 {
		topProject = data.ProjectStats.Projects[0].Project
	}
	topModel := "-"
	if len(data.ModelUsage) > 0 {
		topModel = modelDisplayLabel(data.ModelUsage[0].Model, data.ModelUsage[0].ModelName)
	}
	failureRate := 0.0
	if data.ToolAnalysis != nil && data.ToolAnalysis.TotalCalls > 0 {
		failureRate = float64(data.ToolAnalysis.TotalFailures) / float64(data.ToolAnalysis.TotalCalls) * 100
	}
	summary := cliSummary{
		Provider:        data.Provider,
		TimeRange:       data.TimeRange,
		Messages:        totalMessages,
		Sessions:        totalSessions,
		Commands:        totalCommands,
		Tools:           totalTools,
		ToolFailureRate: failureRate,
		Tokens:          tokens,
		Credits:         credits,
		TopProject:      topProject,
		TopModel:        topModel,
	}
	summary.Insights = buildSummaryInsights(data, summary)
	return summary
}

func buildSummaryInsights(data *DashboardData, summary cliSummary) []string {
	insights := []string{}
	if data.WeekdayStats != nil && len(data.WeekdayStats.WeekdayData) > 0 {
		top := data.WeekdayStats.WeekdayData[0]
		for _, item := range data.WeekdayStats.WeekdayData {
			if item.MessageCount > top.MessageCount {
				top = item
			}
		}
		if top.MessageCount > 0 {
			insights = append(insights, fmt.Sprintf(tr("最活跃星期是 %s，消息数 %s。"), tr(top.WeekdayName), formatInt(top.MessageCount)))
		}
	}
	if data.FailureAnalysis != nil && data.FailureAnalysis.TotalFailures > 0 {
		if top, ok := topConfirmedFailureReason(data.FailureAnalysis.ByReason); ok {
			insights = append(insights, fmt.Sprintf(tr("失败最多的原因是 %s/%s，共 %s 次。"), top.Category, top.Reason, formatInt(top.Count)))
		}
	}
	if summary.Tokens > 0 {
		insights = append(insights, fmt.Sprintf(tr("Token 总量 %s，Top 模型 %s。"), formatCompactInt(summary.Tokens), summary.TopModel))
	}
	return insights
}

func buildCLIFailureReport(data *DashboardData, limit int) cliFailureReport {
	report := cliFailureReport{Provider: data.Provider, TimeRange: data.TimeRange}
	if data.ToolAnalysis != nil {
		report.TotalCalls = data.ToolAnalysis.TotalCalls
		report.TotalFailures = data.ToolAnalysis.TotalFailures
		report.MissingResults = data.ToolAnalysis.MissingResults
		if report.TotalCalls > 0 {
			report.FailureRate = float64(report.TotalFailures) / float64(report.TotalCalls) * 100
		}
		report.ByModelTool = limitSlice(data.ToolAnalysis.ByModel, limit)
	}
	if data.FailureAnalysis != nil {
		report.TotalFailures = data.FailureAnalysis.TotalFailures
		report.TotalSuspected = data.FailureAnalysis.TotalSuspected
		report.ByNature = data.FailureAnalysis.ByNature
		confirmed, suspected := splitFailureReasons(data.FailureAnalysis.ByReason)
		report.ByReason = limitSlice(confirmed, limit)
		report.SuspectedByReason = limitSlice(suspected, limit)
		report.ByToolReason = limitSlice(data.FailureAnalysis.ByToolReason, limit)
	}
	if report.TotalSuspected > 0 {
		suspectInsight := fmt.Sprintf(tr("另有疑似失败 %s 次（仅文本/子串命中，未计入失败率）"), formatInt(report.TotalSuspected))
		if top, ok := topSuspectedFailureReason(report.SuspectedByReason); ok {
			suspectInsight += fmt.Sprintf(tr("；Top 疑似原因 %s/%s，共 %s 次，可用 why --reason %s 下钻。"),
				top.Category, top.Reason, formatInt(top.Count), top.Reason)
		} else {
			suspectInsight += "。"
		}
		report.Insights = append(report.Insights, suspectInsight)
	}
	if len(report.ByReason) > 0 && report.TotalFailures > 0 {
		top := report.ByReason[0]
		report.Insights = append(report.Insights, fmt.Sprintf(tr("Top 失败原因是 %s/%s，共 %s 次。"), top.Category, top.Reason, formatInt(top.Count)))
	}
	if len(report.ByModelTool) > 0 {
		top := report.ByModelTool[0]
		report.Insights = append(report.Insights, fmt.Sprintf(tr("Top 模型工具组合是 %s/%s，失败率 %.1f%%。"), top.Model, top.Tool, top.FailureRate))
	}
	return report
}

func splitFailureReasons(items []FailureReasonStat) (confirmed, suspected []FailureReasonStat) {
	for _, item := range items {
		if isSuspectedFailureReason(item.Reason) {
			suspected = append(suspected, item)
		} else {
			confirmed = append(confirmed, item)
		}
	}
	return confirmed, suspected
}

func topConfirmedFailureReason(items []FailureReasonStat) (FailureReasonStat, bool) {
	for _, item := range items {
		if !isSuspectedFailureReason(item.Reason) {
			return item, true
		}
	}
	return FailureReasonStat{}, false
}

func topSuspectedFailureReason(items []FailureReasonStat) (FailureReasonStat, bool) {
	for _, item := range items {
		if isSuspectedFailureReason(item.Reason) {
			return item, true
		}
	}
	return FailureReasonStat{}, false
}

func buildCLICostReport(data *DashboardData, limit int) cliCostReport {
	return locale(cfg.Language).buildCLICostReport(data, limit)
}

func (lang locale) buildCLICostReport(data *DashboardData, limit int) cliCostReport {
	capabilities := lang.providerCapabilitiesFor(data.Provider)
	report := cliCostReport{Provider: data.Provider, TimeRange: data.TimeRange, Capabilities: &capabilities}
	if capabilities.CacheNote != "" {
		report.Insights = append(report.Insights, lang.text("缓存口径: ")+capabilities.CacheNote+"。")
	}
	// CostAnalysis 缺位、或完全没有任何可记账用量时，退回 ModelUsage 视图（至少给出请求数）。
	// Qoder 的 token 恒 0 但有 credits 与上下文峰值，不能落到这条退回路径上丢数据。
	if data.CostAnalysis == nil ||
		(data.CostAnalysis.Totals.TotalTokens == 0 && data.CostAnalysis.Totals.Credits == 0 && len(data.ModelUsage) > 0) {
		// 降级数据源只有 CachedInputTokens：codex 的 cached 就是缓存读；
		// 其他 provider 的 cached 还含写入，无法拆分时宁可不填，避免误标成读。
		cacheIsReadOnly := Provider(data.Provider) == ProviderCodex
		hasUnsplitCache := false
		for _, model := range limitSlice(data.ModelUsage, limit) {
			cacheReadTokens := 0
			if cacheIsReadOnly {
				cacheReadTokens = model.CachedInputTokens
			} else if model.CachedInputTokens > 0 {
				hasUnsplitCache = true
			}
			report.ByModel = append(report.ByModel, CostModelStat{
				Model:           model.Model,
				ModelName:       model.ModelName,
				RequestCount:    model.Count,
				TotalTokens:     model.Tokens,
				InputTokens:     model.InputTokens,
				OutputTokens:    model.OutputTokens + model.ReasoningOutputTokens,
				CacheReadTokens: cacheReadTokens,
			})
			report.Totals.RequestCount += model.Count
			report.Totals.TotalTokens += model.Tokens
			report.Totals.InputTokens += model.InputTokens
			report.Totals.OutputTokens += model.OutputTokens + model.ReasoningOutputTokens
			report.Totals.CacheReadInputTokens += cacheReadTokens
		}
		if len(report.ByModel) > 0 {
			report.Insights = append(report.Insights, fmt.Sprintf(lang.text("Token 最高模型是 %s，共 %s。"), modelDisplayLabel(report.ByModel[0].Model, report.ByModel[0].ModelName), formatCompactInt(report.ByModel[0].TotalTokens)))
		}
		if hasUnsplitCache {
			report.Insights = append(report.Insights, lang.text("降级数据源缺少缓存读写拆分，缓存列未计入；构建完整缓存后可查看。"))
		}
		return report
	}
	report.Totals = data.CostAnalysis.Totals
	if data.CostAnalysis.Context != nil {
		contextCopy := *data.CostAnalysis.Context
		report.Context = &contextCopy
	}
	report.ByModel = limitSlice(data.CostAnalysis.ByModel, limit)
	report.ByProject = limitSlice(data.CostAnalysis.ByProject, limit)
	report.BySession = limitSlice(data.CostAnalysis.BySession, limit)
	if len(report.ByModel) > 0 {
		if report.Totals.TotalTokens == 0 && report.Totals.Credits > 0 {
			// ByModel 按 token 排序，而 Qoder 的 token 恒 0，首行不代表消耗最高，
			// 需要按积分重新取最值。
			top := report.ByModel[0]
			for _, model := range report.ByModel {
				if model.Credits > top.Credits {
					top = model
				}
			}
			report.Insights = append(report.Insights, fmt.Sprintf(lang.text("积分最高模型是 %s，共 %s（Qoder 口径，官方不下发 token）。"), modelDisplayLabel(top.Model, top.ModelName), formatCredits(top.Credits)))
		} else {
			report.Insights = append(report.Insights, fmt.Sprintf(lang.text("Token 最高模型是 %s，共 %s。"), modelDisplayLabel(report.ByModel[0].Model, report.ByModel[0].ModelName), formatCompactInt(report.ByModel[0].TotalTokens)))
		}
	}
	if est := report.Totals.EstInputTokens; est > 0 {
		top := report.ByModel[0]
		for _, model := range report.ByModel {
			if model.EstInputTokens > top.EstInputTokens {
				top = model
			}
		}
		report.Insights = append(report.Insights, fmt.Sprintf(lang.text("估算输入共 ~%s token，最多的是 %s（~%s）——按 context_usage_ratio×模型窗口推算，仅输入侧、含每轮重复计入的缓存上下文；输出侧无锚点不估算。"), formatCompactInt(est), modelDisplayLabel(top.Model, top.ModelName), formatCompactInt(top.EstInputTokens)))
	}
	if len(report.ByProject) > 0 {
		if report.Totals.TotalTokens == 0 && report.Totals.Credits > 0 {
			// Qoder 的项目维度 token 也是 0：改按积分取最值，避免"共 0"的假洞察。
			top := report.ByProject[0]
			for _, project := range report.ByProject {
				if project.Credits > top.Credits {
					top = project
				}
			}
			report.Insights = append(report.Insights, fmt.Sprintf(lang.text("积分最高项目是 %s，共 %s。"), top.Project, formatCredits(top.Credits)))
		} else {
			report.Insights = append(report.Insights, fmt.Sprintf(lang.text("Token 最高项目是 %s，共 %s。"), report.ByProject[0].Project, formatCompactInt(report.ByProject[0].TotalTokens)))
		}
	}
	return report
}

func outputCLI(value any, format string, w io.Writer) error {
	switch format {
	case "json":
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	case "markdown", "md":
		return writeMarkdown(value, w)
	case "table":
		return writeTable(value, w)
	default:
		return fmt.Errorf(tr("不支持的输出格式 %q，支持 table|json|markdown"), format)
	}
}

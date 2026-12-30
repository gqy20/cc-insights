package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

func writeTable(value any, w io.Writer) error {
	switch v := value.(type) {
	case cliSummary:
		fmt.Fprintf(w, "%s Insights · %s\n\n", providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, "%-12s %s\n", tr("消息数"), formatInt(v.Messages))
		fmt.Fprintf(w, "%-12s %s\n", tr("会话数"), formatInt(v.Sessions))
		fmt.Fprintf(w, "%-12s %s\n", tr("命令调用"), formatInt(v.Commands))
		fmt.Fprintf(w, "%-12s %s\n", tr("工具调用"), formatInt(v.Tools))
		fmt.Fprintf(w, "%-12s %.1f%%\n", tr("工具失败率"), v.ToolFailureRate)
		if v.Tokens == 0 && v.Credits > 0 {
			// Qoder 不下发 token，消耗改积分口径，避免显示成"Token 0"的假空数据。
			fmt.Fprintf(w, "%-12s %s\n", tr("积分"), formatCredits(v.Credits))
		} else {
			fmt.Fprintf(w, "%-12s %s\n", "Token", formatCompactInt(v.Tokens))
		}
		fmt.Fprintf(w, "%-12s %s\n", tr("Top 项目"), v.TopProject)
		fmt.Fprintf(w, "%-12s %s\n", tr("Top 模型"), v.TopModel)
		writeInsights(w, v.Insights)
	case cliFailureReport:
		fmt.Fprintf(w, "%s Failures · %s\n\n", providerTitle(v.Provider), formatRange(v.TimeRange))
		if v.TotalSuspected > 0 {
			fmt.Fprintf(w, tr("工具调用: %s  失败: %s  疑似: %s  Missing: %s  失败率: %.1f%%\n\n"),
				formatInt(v.TotalCalls), formatInt(v.TotalFailures), formatInt(v.TotalSuspected), formatInt(v.MissingResults), v.FailureRate)
		} else {
			fmt.Fprintf(w, tr("工具调用: %s  失败: %s  Missing: %s  失败率: %.1f%%\n\n"),
				formatInt(v.TotalCalls), formatInt(v.TotalFailures), formatInt(v.MissingResults), v.FailureRate)
		}
		writeNameCounts(w, tr("确认失败性质"), v.ByNature)
		if len(v.ByReason) > 0 {
			fmt.Fprintln(w, tr("Top 失败原因:"))
			for _, item := range v.ByReason {
				fmt.Fprintf(w, "  %-16s %-24s %s\n", item.Category, item.Reason, formatInt(item.Count))
			}
		}
		if len(v.SuspectedByReason) > 0 {
			fmt.Fprintln(w, tr("Top 疑似原因（未计入失败率）:"))
			for _, item := range v.SuspectedByReason {
				fmt.Fprintf(w, "  %-16s %-24s %s\n", item.Category, item.Reason, formatInt(item.Count))
			}
		}
		writeInsights(w, v.Insights)
	case cliCostReport:
		fmt.Fprintf(w, "%s Cost · %s\n\n", providerTitle(v.Provider), formatRange(v.TimeRange))
		if v.Totals.TotalTokens == 0 && v.Totals.Credits > 0 {
			// Qoder 口径：官方不下发 token（实测 transcript 与运行日志全为 0），消耗以积分计；
			// 输入 token 用 占比×窗口 推算，前缀 ~ 标记估算值。
			estimate := ""
			if v.Totals.EstInputTokens > 0 {
				estimate = fmt.Sprintf(tr("  估算输入: ~%s"), formatCompactInt(v.Totals.EstInputTokens))
			}
			fmt.Fprintf(w, tr("请求: %s  积分: %s%s\n\n"), formatInt(v.Totals.RequestCount), formatCredits(v.Totals.Credits), estimate)
		} else {
			fmt.Fprintf(w, tr("请求: %s  Token: %s  输出: %s  成本: %s  缓存读取: %s  缓存写入: %s  缓存读占比: %.1f%%"),
				formatInt(v.Totals.RequestCount),
				formatCompactInt(v.Totals.TotalTokens),
				formatCompactInt(v.Totals.OutputTokens),
				formatCost(v.Totals.CostCNY, v.Totals.CostUSD),
				cacheReadValue(v.Capabilities, v.Totals.CacheReadInputTokens),
				cacheWriteValue(v.Capabilities, v.Totals.CacheCreationInputTokens),
				v.Totals.CacheReadRatio)
			if v.Totals.Credits > 0 {
				fmt.Fprintf(w, tr("  积分: %s"), formatCredits(v.Totals.Credits))
			}
			fmt.Fprint(w, "\n\n")
		}
		writeContextEvidence(w, v.Context)
		fmt.Fprintln(w, tr("Top 模型:"))
		fmt.Fprintf(w, "  %-26s %10s %10s %10s %8s %10s %8s\n", tr("模型"), "Token", tr("缓存读"), tr("缓存写"), tr("缓存占比"), tr("成本"), tr("请求"))
		for _, item := range v.ByModel {
			name := modelDisplayLabel(item.Model, item.ModelName)
			if item.TotalTokens == 0 && item.Credits > 0 {
				// Qoder 行：token 列给估算输入（~ 前缀），成本列给积分。
				estimate := "  --  "
				if item.EstInputTokens > 0 {
					estimate = "~" + formatCompactInt(item.EstInputTokens)
				}
				fmt.Fprintf(w, "  %-26s %10s %10s %10s %8s %10s %8s\n", name, estimate, "--", "--", "--", formatCredits(item.Credits), formatInt(item.RequestCount))
				continue
			}
			fmt.Fprintf(w, "  %-26s %10s %10s %10s %8s %10s %8s\n", name, formatCompactInt(item.TotalTokens), cacheReadValue(v.Capabilities, item.CacheReadTokens), cacheWriteValue(v.Capabilities, item.CacheCreationTokens), formatPercentage(item.CacheReadRatio), formatCost(item.CostCNY, item.CostUSD), formatInt(item.RequestCount))
		}
		if len(v.ByProject) > 0 {
			fmt.Fprintln(w, tr("\nTop 项目:"))
			fmt.Fprintf(w, "  %-40s %10s %10s %10s %8s\n", tr("项目"), "Token", tr("缓存读"), tr("缓存写"), tr("缓存占比"))
			for _, item := range v.ByProject {
				fmt.Fprintf(w, "  %-40s %10s %10s %10s %8s\n", item.Project, formatCompactInt(item.TotalTokens), cacheReadValue(v.Capabilities, item.CacheReadTokens), cacheWriteValue(v.Capabilities, item.CacheCreationTokens), formatPercentage(item.CacheReadRatio))
			}
		}
		if len(v.BySession) > 0 {
			fmt.Fprintln(w, tr("\nTop 会话:"))
			fmt.Fprintf(w, "  %-40s %10s %10s %10s %8s\n", tr("会话"), "Token", tr("缓存读"), tr("缓存写"), tr("缓存占比"))
			for _, item := range v.BySession {
				fmt.Fprintf(w, "  %-40s %10s %10s %10s %8s\n", item.SessionID, formatCompactInt(item.TotalTokens), cacheReadValue(v.Capabilities, item.CacheReadTokens), cacheWriteValue(v.Capabilities, item.CacheCreationTokens), formatPercentage(item.CacheReadRatio))
			}
		}
		writeInsights(w, v.Insights)
	case cliCommandReport:
		fmt.Fprintf(w, "%s Commands · %s\n\n", providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("命令族: %s  具体命令: %s  调用: %s\n\n"), formatInt(len(v.ByFamily)), formatInt(v.TotalCommands), formatInt(v.TotalCalls))
		fmt.Fprintln(w, tr("Top 命令族:"))
		for _, item := range v.ByFamily {
			fmt.Fprintf(w, tr("  %-16s %8s  %s%%  未归因=%s  top=%s\n"), item.Family, formatInt(item.CallCount), formatFailureRate(item.FailureRate), formatInt(item.UnattributedCount), item.TopCommand)
			if item.SampleCommand != "" {
				fmt.Fprintf(w, "    %s\n", item.SampleCommand)
			}
		}
		if len(v.RepeatedFailures) > 0 {
			fmt.Fprintln(w, tr("\n重复失败命令"))
			for _, r := range v.RepeatedFailures {
				fmt.Fprintln(w, "- "+r.summary(v.Provider))
			}
		}
		if len(v.RiskyCommands) > 0 {
			fmt.Fprintln(w, tr("\n高风险命令:"))
			for _, item := range v.RiskyCommands {
				fmt.Fprintf(w, "  %-20s %-6s %s%%  %s\n", item.CommandName, item.RiskLevel, formatFailureRate(item.FailureRate), item.RiskReason)
			}
		}
		writeInsights(w, v.Insights)
	case cliCommandCompareReport:
		fmt.Fprintf(w, "%s Commands (compare) · %s\n\n", commandCompareTitle(v.Providers), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("渠道: %s  分层: %s  最小样本: %s\n"), strings.Join(v.Providers, ", "), formatInt(v.TotalStrata), formatInt(v.MinSampleCalls))
		if len(v.SkippedProviders) > 0 {
			fmt.Fprintf(w, tr("跳过渠道: %s\n"), strings.Join(v.SkippedProviders, ", "))
		}
		writeCommandCompareFilterLine(w, v.Filter)
		fmt.Fprintln(w)
		fmt.Fprintf(w, "  %-14s %-32s %-22s %-12s %8s %8s %8s %8s %8s  %s\n",
			"provider", "project", "model", "family", "calls", "fails", "missing", "unknown", "rate", "95%CI")
		for _, item := range v.Strata {
			marker := ""
			if item.LowSample {
				marker = " *"
			}
			fmt.Fprintf(w, "  %-14s %-32s %-22s %-12s %8s %8s %8s %8s %7s%%  %.1f–%.1f%%%s\n",
				providerTitle(item.Provider),
				clipDisplay(item.Project, 32),
				clipDisplay(item.Model, 22),
				clipDisplay(item.Family, 12),
				formatInt(item.CallCount),
				formatInt(item.FailureCount),
				formatInt(item.MissingResultCount),
				formatInt(item.UnattributedCount),
				formatFailureRate(item.FailureRate),
				item.ConfidenceLow,
				item.ConfidenceHigh,
				marker,
			)
		}
		if hasLowSampleStratum(v.Strata) {
			fmt.Fprintln(w, tr("\n* low_sample: 调用数低于最小样本，不能据此判断智能体优劣。"))
		}
		writeInsights(w, v.Insights)
	case cliRecommendationReport:
		fmt.Fprintf(w, "%s Diagnostics · %s\n\n", providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("诊断项: %s\n\n"), formatInt(v.TotalFindings))
		if v.Runtime != nil {
			fmt.Fprintf(w, tr("耗时: prepare=%s  data=%s  rec=%s  total=%s  source=%s\n\n"),
				formatDurationMs(v.Runtime.PrepareDurationMs),
				formatDurationMs(v.Runtime.DataDurationMs),
				formatDurationMs(v.Runtime.RecommendationDurationMs),
				formatDurationMs(v.Runtime.TotalDurationMs),
				v.Runtime.Source)
		}
		for _, item := range v.Recommendations {
			fmt.Fprintf(w, "[%s] %s · %s\n", strings.ToUpper(item.Severity), item.Category, item.Title)
			if item.Summary != "" {
				fmt.Fprintf(w, "  %s\n", item.Summary)
			}
			if len(item.Evidence) > 0 {
				fmt.Fprint(w, tr("  证据:"))
				for _, ev := range item.Evidence {
					if ev.Value == "" {
						continue
					}
					fmt.Fprintf(w, " %s=%s;", ev.Label, previewString(ev.Value, 140))
				}
				fmt.Fprintln(w)
			}
			if item.Interpretation != "" {
				fmt.Fprintf(w, tr("  解释: %s\n"), item.Interpretation)
			}
			if len(item.NextSteps) > 0 {
				fmt.Fprintf(w, tr("  排查: %s\n"), strings.Join(item.NextSteps, " / "))
			}
			if v.Detail {
				writeDiagnosticDetailsTable(w, item)
			}
			writeDrilldownsTable(w, item.Drilldowns)
			fmt.Fprintln(w)
		}
		writeInsights(w, v.Insights)
	case cliPromptReport:
		fmt.Fprintf(w, "%s Prompt Profile · %s\n\n", providerTitle(cliProviderLabel()), formatRange(v.TimeRange))
		writePromptFilter(w, v.Filter)
		fmt.Fprintf(w, tr("真实输入: %s  清洗后: %s  噪声: %s  工具回传: %s  项目: %s  Session: %s\n\n"),
			formatInt(v.RawPrompts),
			formatInt(v.CleanPrompts),
			formatInt(v.NoisePrompts),
			formatInt(v.ToolResultRecords),
			formatInt(v.ProjectCount),
			formatInt(v.SessionCount))
		if v.Runtime != nil {
			fmt.Fprintf(w, tr("耗时: prepare=%s  analysis=%s  total=%s  source=%s\n\n"),
				formatDurationMs(v.Runtime.PrepareDurationMs),
				formatDurationMs(v.Runtime.RecommendationDurationMs),
				formatDurationMs(v.Runtime.TotalDurationMs),
				v.Runtime.Source)
		}
		writePromptCategoriesTable(w, v.ByCategory)
		writeNameCounts(w, tr("高频短指令"), v.TopShortPrompts)
		writeNameCounts(w, tr("Top 项目"), v.TopProjects)
		writePromptPreferencesTable(w, v.Preferences)
		if len(v.Samples) > 0 {
			fmt.Fprintln(w, tr("样例:"))
			for _, sample := range v.Samples {
				fmt.Fprintf(w, "  - %s %s\n", sample.Timestamp, sample.Preview)
			}
			fmt.Fprintln(w)
		}
		writeInsights(w, v.Insights)
	case cliSessionReport:
		fmt.Fprintf(w, "%s Sessions · %s\n\n", providerTitle(v.Provider), formatRange(v.TimeRange))
		writeSessionFilter(w, v.Filter)
		fmt.Fprintf(w, "Session: %s  Plan: %s in / %s out  Task reminders: %s  Todo reminders: %s\n\n",
			formatInt(v.TotalSessions),
			formatInt(v.PlanLifecycle.EntryCount),
			formatInt(v.PlanLifecycle.ExitCount),
			formatInt(v.ReminderSummary.TaskReminderCount),
			formatInt(v.ReminderSummary.TodoReminderCount))
		writeSessionItemsTable(w, tr("长会话"), v.LongRunning)
		writeSessionItemsTable(w, tr("高失败会话"), v.TopFailures)
		writeSessionDiagnosticsTable(w, v.SessionDiagnostics)
		if len(v.FailureSamples) > 0 {
			fmt.Fprintln(w, tr("失败样例:"))
			for _, sample := range v.FailureSamples {
				fmt.Fprintf(w, "  %s %s %s/%s %s\n", sample.Timestamp, sample.Tool, sample.Category, sample.Reason, sample.Project)
				if sample.ContentPreview != "" {
					fmt.Fprintf(w, "    %s\n", sample.ContentPreview)
				}
			}
			fmt.Fprintln(w)
		}
		if len(v.SessionHooks) > 0 {
			writeSessionHooksTable(w, v.SessionHooks)
		} else {
			writeHookStatsTable(w, v.Hooks)
		}
		writeInsights(w, v.Insights)
	case cliInspectFailuresReport:
		fmt.Fprintf(w, "%s Failure Inspection · %s\n\n", providerTitle(cliProviderLabel()), formatRange(v.TimeRange))
		writeFailureFilter(w, v.Filter)
		fmt.Fprintf(w, tr("样例: %s/%s matched\n\n"), formatInt(v.Summary.MatchedSamples), formatInt(v.Summary.AvailableSamples))
		writeNameCounts(w, tr("Top 工具"), v.Summary.TopTools)
		writeNameCounts(w, tr("Top 项目"), v.Summary.TopProjects)
		fmt.Fprintln(w, tr("样例:"))
		for _, sample := range v.Samples {
			basis := ""
			if sample.Basis != "" {
				basis = fmt.Sprintf(tr(" [判定:%s]"), sample.Basis)
			}
			if sample.Nature != "" {
				basis += tr(" [性质:") + sample.Nature + "]"
			}
			fmt.Fprintf(w, "- %s %s %s/%s%s %s\n", sample.Timestamp, sample.Tool, sample.Category, sample.Reason, basis, sample.Project)
			if sample.ContentPreview != "" {
				fmt.Fprintf(w, "  %s\n", sample.ContentPreview)
			}
		}
		writeInsights(w, v.Insights)
	default:
		return fmt.Errorf(tr("不支持 table 输出类型 %T"), value)
	}
	return nil
}

func writeMarkdown(value any, w io.Writer) error {
	switch v := value.(type) {
	case cliSummary:
		fmt.Fprintf(w, tr("# %s Insights\n\n范围: %s\n\n"), providerTitle(v.Provider), formatRange(v.TimeRange))
		metricLabel, metricValue := "Token", formatCompactInt(v.Tokens)
		if v.Tokens == 0 && v.Credits > 0 {
			metricLabel, metricValue = tr("积分"), formatCredits(v.Credits)
		}
		fmt.Fprintf(w, tr("- 消息数: %s\n- 会话数: %s\n- %s: %s\n- 工具失败率: %.1f%%\n- Top 项目: %s\n- Top 模型: %s\n"),
			formatInt(v.Messages), formatInt(v.Sessions), metricLabel, metricValue, v.ToolFailureRate, v.TopProject, v.TopModel)
		writeMarkdownInsights(w, v.Insights)
	case cliFailureReport:
		fmt.Fprintf(w, tr("# %s Failures\n\n范围: %s\n\n"), providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("- 工具调用: %s\n- 失败: %s\n- Missing: %s\n- 失败率: %.1f%%\n\n"), formatInt(v.TotalCalls), formatInt(v.TotalFailures), formatInt(v.MissingResults), v.FailureRate)
		writeMarkdownNameCounts(w, tr("确认失败性质"), v.ByNature)
		if len(v.ByReason) > 0 {
			fmt.Fprintln(w, tr("## Top 失败原因"))
			fmt.Fprintln(w)
			for _, item := range v.ByReason {
				fmt.Fprintf(w, "- `%s/%s`: %s\n", item.Category, item.Reason, formatInt(item.Count))
			}
		}
		if len(v.SuspectedByReason) > 0 {
			fmt.Fprintln(w, tr("## Top 疑似原因（未计入失败率）"))
			fmt.Fprintln(w)
			for _, item := range v.SuspectedByReason {
				fmt.Fprintf(w, "- `%s/%s`: %s\n", item.Category, item.Reason, formatInt(item.Count))
			}
		}
		writeMarkdownInsights(w, v.Insights)
	case cliCostReport:
		fmt.Fprintf(w, tr("# %s Cost\n\n范围: %s\n\n"), providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("- 请求: %s\n"), formatInt(v.Totals.RequestCount))
		if v.Totals.TotalTokens == 0 && v.Totals.Credits > 0 {
			fmt.Fprintf(w, tr("- 积分: %s\n"), formatCredits(v.Totals.Credits))
			if v.Totals.EstInputTokens > 0 {
				fmt.Fprintf(w, tr("- 估算输入: ~%s（按 占比×窗口 推算，仅输入侧）\n"), formatCompactInt(v.Totals.EstInputTokens))
			}
		} else {
			fmt.Fprintf(w, tr("- Token: %s\n- 输出: %s\n- 成本: %s\n- 缓存读取: %s\n- 缓存写入: %s\n- 缓存读占比: %.1f%%\n"), formatCompactInt(v.Totals.TotalTokens), formatCompactInt(v.Totals.OutputTokens), formatCost(v.Totals.CostCNY, v.Totals.CostUSD), cacheReadValue(v.Capabilities, v.Totals.CacheReadInputTokens), cacheWriteValue(v.Capabilities, v.Totals.CacheCreationInputTokens), v.Totals.CacheReadRatio)
			if v.Totals.Credits > 0 {
				fmt.Fprintf(w, tr("- 积分: %s\n"), formatCredits(v.Totals.Credits))
			}
		}
		for _, line := range contextEvidence(v.Context) {
			fmt.Fprintf(w, "- %s\n", line)
		}
		fmt.Fprintln(w, tr("\n## Top 模型"))
		fmt.Fprintln(w)
		for _, item := range v.ByModel {
			label := modelDisplayLabel(item.Model, item.ModelName)
			if item.TotalTokens == 0 && item.Credits > 0 {
				metric := formatCredits(item.Credits)
				if item.EstInputTokens > 0 {
					metric = fmt.Sprintf(tr("~%s 输入 · %s"), formatCompactInt(item.EstInputTokens), formatCredits(item.Credits))
				}
				fmt.Fprintf(w, "- `%s`: %s (%s requests)\n", label, metric, formatInt(item.RequestCount))
				continue
			}
			fmt.Fprintf(w, tr("- `%s`: %s · 缓存读 %s / 写 %s（占比 %s） · %s (%s requests)\n"), label, formatCompactInt(item.TotalTokens), cacheReadValue(v.Capabilities, item.CacheReadTokens), cacheWriteValue(v.Capabilities, item.CacheCreationTokens), formatPercentage(item.CacheReadRatio), formatCost(item.CostCNY, item.CostUSD), formatInt(item.RequestCount))
		}
		if len(v.ByProject) > 0 {
			fmt.Fprintln(w, tr("\n## Top 项目"))
			fmt.Fprintln(w)
			for _, item := range v.ByProject {
				fmt.Fprintf(w, tr("- `%s`: %s · 缓存读 %s / 写 %s（占比 %s）\n"), item.Project, formatCompactInt(item.TotalTokens), cacheReadValue(v.Capabilities, item.CacheReadTokens), cacheWriteValue(v.Capabilities, item.CacheCreationTokens), formatPercentage(item.CacheReadRatio))
			}
		}
		if len(v.BySession) > 0 {
			fmt.Fprintln(w, tr("\n## Top 会话"))
			fmt.Fprintln(w)
			for _, item := range v.BySession {
				fmt.Fprintf(w, tr("- `%s`: %s · 缓存读 %s / 写 %s（占比 %s）\n"), item.SessionID, formatCompactInt(item.TotalTokens), cacheReadValue(v.Capabilities, item.CacheReadTokens), cacheWriteValue(v.Capabilities, item.CacheCreationTokens), formatPercentage(item.CacheReadRatio))
			}
		}
		writeMarkdownInsights(w, v.Insights)
	case cliCommandReport:
		fmt.Fprintf(w, tr("# %s Commands\n\n范围: %s\n\n"), providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("- 命令族: %s\n- 具体命令: %s\n- 调用: %s\n\n"), formatInt(len(v.ByFamily)), formatInt(v.TotalCommands), formatInt(v.TotalCalls))
		fmt.Fprintln(w, tr("## Top 命令族"))
		fmt.Fprintln(w)
		for _, item := range v.ByFamily {
			fmt.Fprintf(w, tr("- `%s`: %s, 失败率 %s%%, 未归因 %s, top `%s`\n"), item.Family, formatInt(item.CallCount), formatFailureRate(item.FailureRate), formatInt(item.UnattributedCount), item.TopCommand)
			if item.SampleCommand != "" {
				fmt.Fprintf(w, "  - %s\n", item.SampleCommand)
			}
		}
		if len(v.RepeatedFailures) > 0 {
			fmt.Fprintln(w, tr("\n重复失败命令"))
			for _, r := range v.RepeatedFailures {
				fmt.Fprintln(w, "- "+r.summary(v.Provider))
			}
		}
		if len(v.RiskyCommands) > 0 {
			fmt.Fprintln(w, tr("\n## 高风险命令"))
			fmt.Fprintln(w)
			for _, item := range v.RiskyCommands {
				fmt.Fprintf(w, tr("- `%s`: %s, 失败率 %s%%, %s\n"), item.CommandName, item.RiskLevel, formatFailureRate(item.FailureRate), item.RiskReason)
			}
		}
		writeMarkdownInsights(w, v.Insights)
	case cliCommandCompareReport:
		fmt.Fprintf(w, tr("# %s Commands (compare)\n\n范围: %s\n\n"), commandCompareTitle(v.Providers), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("- 渠道: %s\n- 分层: %s\n- 最小样本: %s\n"), strings.Join(v.Providers, ", "), formatInt(v.TotalStrata), formatInt(v.MinSampleCalls))
		if len(v.SkippedProviders) > 0 {
			fmt.Fprintf(w, tr("- 跳过渠道: %s\n"), strings.Join(v.SkippedProviders, ", "))
		}
		if line := commandCompareFilterText(v.Filter); line != "" {
			fmt.Fprintf(w, tr("- 筛选: %s\n"), line)
		}
		fmt.Fprintln(w, tr("\n| 渠道 | 项目 | 模型 | 命令族 | 调用 | 失败 | Missing | 未归因 | 失败率 | 95% CI |"))
		fmt.Fprintln(w, "| --- | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | --- |")
		for _, item := range v.Strata {
			low := ""
			if item.LowSample {
				low = " *"
			}
			fmt.Fprintf(w, "| %s | `%s` | `%s` | `%s` | %s | %s | %s | %s | %s%%%s | %.1f–%.1f%% |\n",
				providerTitle(item.Provider),
				markdownCell(item.Project),
				markdownCell(item.Model),
				markdownCell(item.Family),
				formatInt(item.CallCount),
				formatInt(item.FailureCount),
				formatInt(item.MissingResultCount),
				formatInt(item.UnattributedCount),
				formatFailureRate(item.FailureRate),
				low,
				item.ConfidenceLow,
				item.ConfidenceHigh,
			)
		}
		if hasLowSampleStratum(v.Strata) {
			fmt.Fprintln(w, tr("\n\\* low_sample: 调用数低于最小样本，不能据此判断智能体优劣。"))
		}
		writeMarkdownInsights(w, v.Insights)
	case cliRecommendationReport:
		fmt.Fprintf(w, tr("# %s Diagnostics\n\n范围: %s\n\n"), providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("- 诊断项: %s\n\n"), formatInt(v.TotalFindings))
		if v.Runtime != nil {
			fmt.Fprintf(w, tr("- 准备耗时: %s\n- 数据耗时: %s\n- 诊断耗时: %s\n- 总耗时: %s\n- 数据源: `%s`\n\n"),
				formatDurationMs(v.Runtime.PrepareDurationMs),
				formatDurationMs(v.Runtime.DataDurationMs),
				formatDurationMs(v.Runtime.RecommendationDurationMs),
				formatDurationMs(v.Runtime.TotalDurationMs),
				v.Runtime.Source)
		}
		for _, item := range v.Recommendations {
			fmt.Fprintf(w, "## %s\n\n", item.Title)
			fmt.Fprintf(w, tr("- 分类: `%s`\n- 严重度: `%s`\n- 置信度: `%s`\n"), item.Category, item.Severity, item.Confidence)
			if item.Summary != "" {
				fmt.Fprintf(w, tr("- 摘要: %s\n"), item.Summary)
			}
			if len(item.Evidence) > 0 {
				fmt.Fprintln(w, tr("\n证据:"))
				for _, ev := range item.Evidence {
					if ev.Value == "" {
						continue
					}
					fmt.Fprintf(w, "- %s: %s\n", ev.Label, ev.Value)
				}
			}
			if item.Interpretation != "" {
				fmt.Fprintf(w, tr("\n解释:\n%s\n"), item.Interpretation)
			}
			writeDiagnosticDetailsMarkdown(w, item)
			if len(item.NextSteps) > 0 {
				fmt.Fprintln(w, tr("\n下一步:"))
				for _, step := range item.NextSteps {
					fmt.Fprintf(w, "- %s\n", step)
				}
			}
			writeDrilldownsMarkdown(w, item.Drilldowns)
			fmt.Fprintln(w)
		}
		writeMarkdownInsights(w, v.Insights)
	case cliPromptReport:
		fmt.Fprintf(w, tr("# %s Prompt Profile\n\n范围: %s\n\n"), providerTitle(cliProviderLabel()), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("- 真实输入: %s\n- 清洗后: %s\n- 噪声: %s\n- 工具回传: %s\n- 项目: %s\n- Session: %s\n\n"),
			formatInt(v.RawPrompts),
			formatInt(v.CleanPrompts),
			formatInt(v.NoisePrompts),
			formatInt(v.ToolResultRecords),
			formatInt(v.ProjectCount),
			formatInt(v.SessionCount))
		if v.Runtime != nil {
			fmt.Fprintf(w, tr("- 准备耗时: %s\n- 分析耗时: %s\n- 总耗时: %s\n- 数据源: `%s`\n\n"),
				formatDurationMs(v.Runtime.PrepareDurationMs),
				formatDurationMs(v.Runtime.RecommendationDurationMs),
				formatDurationMs(v.Runtime.TotalDurationMs),
				v.Runtime.Source)
		}
		writePromptCategoriesMarkdown(w, v.ByCategory)
		writeMarkdownNameCounts(w, tr("高频短指令"), v.TopShortPrompts)
		writeMarkdownNameCounts(w, tr("Top 项目"), v.TopProjects)
		writePromptPreferencesMarkdown(w, v.Preferences)
		if len(v.Samples) > 0 {
			fmt.Fprintln(w, tr("## 样例"))
			fmt.Fprintln(w)
			for _, sample := range v.Samples {
				fmt.Fprintf(w, "- `%s` %s\n", sample.Timestamp, sample.Preview)
			}
			fmt.Fprintln(w)
		}
		writeMarkdownInsights(w, v.Insights)
	case cliSessionReport:
		fmt.Fprintf(w, tr("# %s Sessions\n\n范围: %s\n\n"), providerTitle(v.Provider), formatRange(v.TimeRange))
		fmt.Fprintf(w, "- Session: %s\n- Plan: %s in / %s out\n- Task reminders: %s\n- Todo reminders: %s\n\n",
			formatInt(v.TotalSessions),
			formatInt(v.PlanLifecycle.EntryCount),
			formatInt(v.PlanLifecycle.ExitCount),
			formatInt(v.ReminderSummary.TaskReminderCount),
			formatInt(v.ReminderSummary.TodoReminderCount))
		writeSessionItemsMarkdown(w, tr("长会话"), v.LongRunning)
		writeSessionItemsMarkdown(w, tr("高失败会话"), v.TopFailures)
		writeSessionDiagnosticsMarkdown(w, v.SessionDiagnostics)
		if len(v.FailureSamples) > 0 {
			fmt.Fprintln(w, tr("## 失败样例"))
			fmt.Fprintln(w)
			for _, sample := range v.FailureSamples {
				fmt.Fprintf(w, "- `%s` `%s` `%s/%s` `%s`\n", sample.Timestamp, sample.Tool, sample.Category, sample.Reason, sample.Project)
				if sample.ContentPreview != "" {
					fmt.Fprintf(w, "  - %s\n", sample.ContentPreview)
				}
			}
			fmt.Fprintln(w)
		}
		if len(v.SessionHooks) > 0 {
			writeSessionHooksMarkdown(w, v.SessionHooks)
		} else {
			writeHookStatsMarkdown(w, v.Hooks)
		}
		writeMarkdownInsights(w, v.Insights)
	case cliInspectFailuresReport:
		fmt.Fprintf(w, tr("# %s Failure Inspection\n\n范围: %s\n\n"), providerTitle(cliProviderLabel()), formatRange(v.TimeRange))
		fmt.Fprintf(w, tr("匹配样例: %s/%s\n\n"), formatInt(v.Summary.MatchedSamples), formatInt(v.Summary.AvailableSamples))
		writeMarkdownNameCounts(w, tr("Top 工具"), v.Summary.TopTools)
		writeMarkdownNameCounts(w, tr("Top 项目"), v.Summary.TopProjects)
		fmt.Fprintln(w, tr("## 样例"))
		fmt.Fprintln(w)
		for _, sample := range v.Samples {
			if sample.Nature != "" {
				fmt.Fprintf(w, tr("- 性质 `%s`\n"), sample.Nature)
			}
			fmt.Fprintf(w, "- `%s` `%s` `%s/%s` `%s`\n", sample.Timestamp, sample.Tool, sample.Category, sample.Reason, sample.Project)
			if sample.ContentPreview != "" {
				fmt.Fprintf(w, "  - %s\n", sample.ContentPreview)
			}
		}
		writeMarkdownInsights(w, v.Insights)
	default:
		return fmt.Errorf(tr("不支持 markdown 输出类型 %T"), value)
	}
	return nil
}

func writeFailureFilter(w io.Writer, filter cliInspectFailureFilter) {
	parts := []string{}
	if filter.Nature != "" {
		parts = append(parts, "nature="+filter.Nature)
	}
	if filter.Reason != "" {
		parts = append(parts, "reason="+filter.Reason)
	}
	if filter.Category != "" {
		parts = append(parts, "category="+filter.Category)
	}
	if filter.Tool != "" {
		parts = append(parts, "tool="+filter.Tool)
	}
	if filter.Model != "" {
		parts = append(parts, "model="+filter.Model)
	}
	if filter.Project != "" {
		parts = append(parts, "project="+filter.Project)
	}
	if filter.Session != "" {
		parts = append(parts, "session="+filter.Session)
	}
	if len(parts) == 0 {
		fmt.Fprintln(w, tr("过滤: none"))
		return
	}
	fmt.Fprintf(w, tr("过滤: %s\n"), strings.Join(parts, ", "))
}

func writeSessionFilter(w io.Writer, filter cliSessionReportFilter) {
	parts := []string{}
	if filter.Session != "" {
		parts = append(parts, "session="+filter.Session)
	}
	if filter.Project != "" {
		parts = append(parts, "project="+filter.Project)
	}
	if len(parts) == 0 {
		fmt.Fprintln(w, tr("过滤: none"))
		return
	}
	fmt.Fprintf(w, tr("过滤: %s\n"), strings.Join(parts, ", "))
}

func writePromptFilter(w io.Writer, filter cliPromptReportFilter) {
	parts := []string{}
	if filter.Project != "" {
		parts = append(parts, "project="+filter.Project)
	}
	if filter.Session != "" {
		parts = append(parts, "session="+filter.Session)
	}
	if len(parts) == 0 {
		fmt.Fprintln(w, tr("过滤: none"))
		return
	}
	fmt.Fprintf(w, tr("过滤: %s\n"), strings.Join(parts, ", "))
}

func writePromptCategoriesTable(w io.Writer, items []promptCategoryStat) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("输入类型:"))
	for _, item := range items {
		fmt.Fprintf(w, "  %-18s %s\n", item.Name, formatInt(item.Count))
		for _, example := range item.Examples {
			fmt.Fprintf(w, "    - %s\n", example.Preview)
		}
	}
	fmt.Fprintln(w)
}

func writePromptPreferencesTable(w io.Writer, items []promptPreferenceItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("候选协作规则:"))
	for _, item := range items {
		fmt.Fprintf(w, "  [%s] %s · %s\n", strings.ToUpper(item.Confidence), item.Title, item.Summary)
		fmt.Fprintf(w, tr("    建议: %s\n"), item.Suggestion)
		for _, evidence := range item.Evidence {
			fmt.Fprintf(w, tr("    证据: %s\n"), evidence.Preview)
		}
	}
	fmt.Fprintln(w)
}

func writePromptCategoriesMarkdown(w io.Writer, items []promptCategoryStat) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("## 输入类型"))
	fmt.Fprintln(w)
	for _, item := range items {
		fmt.Fprintf(w, "- `%s`: %s\n", item.Name, formatInt(item.Count))
		for _, example := range item.Examples {
			fmt.Fprintf(w, "  - %s\n", example.Preview)
		}
	}
	fmt.Fprintln(w)
}

func writePromptPreferencesMarkdown(w io.Writer, items []promptPreferenceItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("## 候选协作规则"))
	fmt.Fprintln(w)
	for _, item := range items {
		fmt.Fprintf(w, "- **%s** (`%s`, %s): %s\n", item.Title, item.Confidence, formatInt(item.Count), item.Suggestion)
		for _, evidence := range item.Evidence {
			fmt.Fprintf(w, tr("  - 证据: %s\n"), evidence.Preview)
		}
	}
	fmt.Fprintln(w)
}

func writeSessionItemsTable(w io.Writer, title string, items []SessionAnalysisItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, title+":")
	for _, item := range items {
		fmt.Fprintf(w, "  %-24s %8s  fail=%s  tok=%s  %s\n",
			item.SessionID,
			formatDurationMs(item.DurationMs),
			formatInt(item.ToolFailureCount),
			formatCompactInt(item.TotalTokens),
			item.Project)
		if item.Title != "" {
			fmt.Fprintf(w, "    %s\n", item.Title)
		}
	}
	fmt.Fprintln(w)
}

func writeSessionDiagnosticsTable(w io.Writer, items []cliSessionDiagnostic) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("异常解释:"))
	for _, item := range items {
		fmt.Fprintf(w, "  %-24s %8s  fail=%s/%s %s%%  tok=%s  %s\n",
			item.SessionID,
			formatDurationMs(item.DurationMs),
			formatInt(item.ToolFailureCount),
			formatInt(item.ToolCallCount),
			formatFailureRate(item.FailureRate),
			formatCompactInt(item.TotalTokens),
			item.Project)
		if len(item.Reasons) > 0 {
			fmt.Fprintf(w, tr("    Top 原因: %s\n"), joinNameCounts(item.Reasons))
		}
		if len(item.Tools) > 0 {
			fmt.Fprintf(w, tr("    Top 工具: %s\n"), joinNameCounts(item.Tools))
		}
		if item.SlowestCall != nil {
			fmt.Fprintf(w, tr("    最慢调用: %s %s %s\n"),
				item.SlowestCall.Tool,
				formatDurationMs(item.SlowestCall.DurationMs),
				previewString(item.SlowestCall.Category, 80))
		}
		if len(item.Signals) > 0 {
			fmt.Fprintf(w, tr("    信号: %s\n"), strings.Join(item.Signals, ", "))
		}
		writeDrilldownsTable(w, item.NextSteps)
	}
	fmt.Fprintln(w)
}

func writeHookStatsTable(w io.Writer, items []HookStatItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("Hook 运行时间与效果:"))
	fmt.Fprintf(w, "  %-22s %-16s %8s %8s %8s %7s %7s  %s\n", "NAME", "EVENT", "SUCCESS", "CANCEL", "ERROR", "FAIL%", "SESSIONS", "AVG")
	for _, item := range items {
		fmt.Fprintf(w, "  %-22.22s %-16.16s %8s %8s %8s %6.1f%% %7s  %s\n",
			item.HookName, item.HookEvent,
			formatInt(item.SuccessCount), formatInt(item.CancelledCount), formatInt(item.ErrorCount),
			item.FailureRate, formatInt(item.SessionCount), formatDurationMs(int64(item.AvgDurationMs)))
		if item.LastCommand != "" {
			fmt.Fprintf(w, "    %s\n", item.LastCommand)
		}
	}
	fmt.Fprintln(w)
}

func writeHookStatsMarkdown(w io.Writer, items []HookStatItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("## Hook 运行时间与效果"))
	fmt.Fprintln(w)
	for _, item := range items {
		fmt.Fprintf(w, tr("- `%s` (%s): 成功 %s / 取消 %s / 失败 %s, 失败率 %.1f%%, 平均 %s, 涉及 %s session\n"),
			item.HookName, item.HookEvent,
			formatInt(item.SuccessCount), formatInt(item.CancelledCount), formatInt(item.ErrorCount),
			item.FailureRate, formatDurationMs(int64(item.AvgDurationMs)), formatInt(item.SessionCount))
	}
	fmt.Fprintln(w)
}

func writeSessionHooksTable(w io.Writer, items []SessionHookStat) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("该 Session 的 Hook 明细:"))
	fmt.Fprintf(w, "  %-22s %-16s %8s %8s %8s %7s  %s\n", "NAME", "EVENT", "SUCCESS", "CANCEL", "ERROR", "FAIL%", "AVG")
	for _, item := range items {
		fmt.Fprintf(w, "  %-22.22s %-16.16s %8s %8s %8s %6.1f%%  %s\n",
			item.HookName, item.HookEvent,
			formatInt(item.SuccessCount), formatInt(item.CancelledCount), formatInt(item.ErrorCount),
			item.FailureRate, formatDurationMs(int64(item.AvgDurationMs)))
		if item.LastError != "" {
			fmt.Fprintf(w, "    %s\n", item.LastError)
		}
	}
	fmt.Fprintln(w)
}

func writeSessionHooksMarkdown(w io.Writer, items []SessionHookStat) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("## 该 Session 的 Hook 明细"))
	fmt.Fprintln(w)
	for _, item := range items {
		fmt.Fprintf(w, tr("- `%s` (%s): 成功 %s / 取消 %s / 失败 %s, 失败率 %.1f%%, 平均 %s\n"),
			item.HookName, item.HookEvent,
			formatInt(item.SuccessCount), formatInt(item.CancelledCount), formatInt(item.ErrorCount),
			item.FailureRate, formatDurationMs(int64(item.AvgDurationMs)))
	}
	fmt.Fprintln(w)
}

func writeSessionItemsMarkdown(w io.Writer, title string, items []SessionAnalysisItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(w, "## %s\n\n", title)
	for _, item := range items {
		fmt.Fprintf(w, "- `%s`: %s, fail=%s, token=%s, `%s`\n",
			item.SessionID,
			formatDurationMs(item.DurationMs),
			formatInt(item.ToolFailureCount),
			formatCompactInt(item.TotalTokens),
			item.Project)
		if item.Title != "" {
			fmt.Fprintf(w, "  - %s\n", item.Title)
		}
	}
	fmt.Fprintln(w)
}

func writeSessionDiagnosticsMarkdown(w io.Writer, items []cliSessionDiagnostic) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, tr("## 异常解释"))
	fmt.Fprintln(w)
	for _, item := range items {
		fmt.Fprintf(w, "- `%s`: %s, fail=%s/%s (%s%%), token=%s, `%s`\n",
			item.SessionID,
			formatDurationMs(item.DurationMs),
			formatInt(item.ToolFailureCount),
			formatInt(item.ToolCallCount),
			formatFailureRate(item.FailureRate),
			formatCompactInt(item.TotalTokens),
			item.Project)
		if len(item.Reasons) > 0 {
			fmt.Fprintf(w, tr("  - Top 原因: %s\n"), joinNameCounts(item.Reasons))
		}
		if len(item.Tools) > 0 {
			fmt.Fprintf(w, tr("  - Top 工具: %s\n"), joinNameCounts(item.Tools))
		}
		if item.SlowestCall != nil {
			fmt.Fprintf(w, tr("  - 最慢调用: `%s` %s `%s`\n"), item.SlowestCall.Tool, formatDurationMs(item.SlowestCall.DurationMs), item.SlowestCall.Category)
		}
		if len(item.Signals) > 0 {
			fmt.Fprintf(w, tr("  - 信号: `%s`\n"), strings.Join(item.Signals, "`, `"))
		}
	}
	fmt.Fprintln(w)
}

func joinNameCounts(items []nameCount) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprintf("%s=%s", item.Name, formatInt(item.Count)))
	}
	return strings.Join(parts, ", ")
}

func writeDrilldownsTable(w io.Writer, commands []diagnosticCommand) {
	if len(commands) == 0 {
		return
	}
	parts := make([]string, 0, len(commands))
	for _, command := range commands {
		if command.Command == "" {
			continue
		}
		if command.Label != "" {
			parts = append(parts, command.Label+": `"+command.Command+"`")
			continue
		}
		parts = append(parts, "`"+command.Command+"`")
	}
	if len(parts) > 0 {
		fmt.Fprintf(w, tr("  下钻: %s\n"), strings.Join(parts, " / "))
	}
}

func writeDrilldownsMarkdown(w io.Writer, commands []diagnosticCommand) {
	if len(commands) == 0 {
		return
	}
	fmt.Fprintln(w, tr("\n下钻命令:"))
	for _, command := range commands {
		if command.Command == "" {
			continue
		}
		if command.Label != "" {
			fmt.Fprintf(w, "- %s: `%s`\n", command.Label, command.Command)
			continue
		}
		fmt.Fprintf(w, "- `%s`\n", command.Command)
	}
}

func writeDiagnosticDetailsTable(w io.Writer, item diagnosticFinding) {
	if item.Trigger != nil {
		fmt.Fprintf(w, tr("  触发: metric=%s; value=%s; threshold=%s; source=%s\n"),
			item.Trigger.Metric, item.Trigger.Value, item.Trigger.Threshold, item.Trigger.Source)
		if item.Trigger.Rationale != "" {
			fmt.Fprintf(w, tr("  触发解释: %s\n"), item.Trigger.Rationale)
		}
	}
	if len(item.Targets) > 0 {
		fmt.Fprintf(w, tr("  优化目标: %s\n"), strings.Join(item.Targets, ", "))
	}
	if len(item.RootCauses) > 0 {
		fmt.Fprintln(w, tr("  根因候选:"))
		for _, cause := range item.RootCauses {
			fmt.Fprintf(w, "    - %s [%s] -> %s: %s\n", cause.Type, cause.Confidence, cause.RecommendationTarget, cause.Summary)
			if len(cause.Evidence) > 0 {
				fmt.Fprintf(w, tr("      依据: %s\n"), strings.Join(cause.Evidence, "; "))
			}
		}
	}
	if len(item.Examples) > 0 {
		fmt.Fprintln(w, tr("  样例:"))
		for _, example := range item.Examples {
			fmt.Fprintf(w, "    - %s %s/%s %s\n", example.Tool, example.Category, example.Reason, example.Project)
			if example.ContentPreview != "" {
				fmt.Fprintf(w, "      %s\n", previewString(example.ContentPreview, 140))
			}
		}
	}
	if len(item.Actions) > 0 {
		fmt.Fprintln(w, tr("  建议动作:"))
		for _, action := range item.Actions {
			fmt.Fprintf(w, "    - %s: %s (%s)\n", action.Target, action.Action, action.Why)
		}
	}
}

func writeDiagnosticDetailsMarkdown(w io.Writer, item diagnosticFinding) {
	if item.Trigger != nil {
		fmt.Fprintln(w, tr("\n触发条件:"))
		fmt.Fprintf(w, "- metric: `%s`\n- value: `%s`\n- threshold: `%s`\n- source: `%s`\n",
			item.Trigger.Metric, item.Trigger.Value, item.Trigger.Threshold, item.Trigger.Source)
		if item.Trigger.Rationale != "" {
			fmt.Fprintf(w, "- rationale: %s\n", item.Trigger.Rationale)
		}
	}
	if len(item.Targets) > 0 {
		fmt.Fprintln(w, tr("\n优化目标:"))
		for _, target := range item.Targets {
			fmt.Fprintf(w, "- `%s`\n", target)
		}
	}
	if len(item.RootCauses) > 0 {
		fmt.Fprintln(w, tr("\n根因候选:"))
		for _, cause := range item.RootCauses {
			fmt.Fprintf(w, "- `%s` (%s -> `%s`): %s\n", cause.Type, cause.Confidence, cause.RecommendationTarget, cause.Summary)
			if len(cause.Evidence) > 0 {
				for _, ev := range cause.Evidence {
					fmt.Fprintf(w, "  - %s\n", ev)
				}
			}
		}
	}
	if len(item.Examples) > 0 {
		fmt.Fprintln(w, tr("\n样例:"))
		for _, example := range item.Examples {
			fmt.Fprintf(w, "- `%s` `%s/%s` `%s`\n", example.Tool, example.Category, example.Reason, example.Project)
			if example.ContentPreview != "" {
				fmt.Fprintf(w, "  - %s\n", previewString(example.ContentPreview, 180))
			}
		}
	}
	if len(item.Actions) > 0 {
		fmt.Fprintln(w, tr("\n建议动作:"))
		for _, action := range item.Actions {
			fmt.Fprintf(w, "- `%s`: %s\n", action.Target, action.Action)
			if action.Why != "" {
				fmt.Fprintf(w, tr("  - 原因: %s\n"), action.Why)
			}
		}
	}
}

func writeNameCounts(w io.Writer, title string, items []nameCount) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintln(w, title+":")
	for _, item := range items {
		fmt.Fprintf(w, "  %-40s %s\n", item.Name, formatInt(item.Count))
	}
	fmt.Fprintln(w)
}

func writeMarkdownNameCounts(w io.Writer, title string, items []nameCount) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(w, "## %s\n\n", title)
	for _, item := range items {
		fmt.Fprintf(w, "- `%s`: %s\n", item.Name, formatInt(item.Count))
	}
	fmt.Fprintln(w)
}

func writeInsights(w io.Writer, insights []string) {
	if len(insights) == 0 {
		return
	}
	fmt.Fprintln(w, tr("\n主要发现:"))
	for _, insight := range insights {
		fmt.Fprintf(w, "- %s\n", insight)
	}
}

func commandCompareTitle(providers []string) string {
	if len(providers) == 1 {
		return providerTitle(providers[0])
	}
	return providerTitle(string(ProviderAll))
}

func commandCompareFilterText(f cliCommandCompareFilter) string {
	parts := make([]string, 0, 3)
	if f.Project != "" {
		parts = append(parts, "project="+f.Project)
	}
	if f.Model != "" {
		parts = append(parts, "model="+f.Model)
	}
	if f.Family != "" {
		parts = append(parts, "family="+f.Family)
	}
	return strings.Join(parts, " ")
}

func writeCommandCompareFilterLine(w io.Writer, f cliCommandCompareFilter) {
	if line := commandCompareFilterText(f); line != "" {
		fmt.Fprintf(w, tr("筛选: %s\n"), line)
	}
}

func hasLowSampleStratum(rows []cliCommandStratum) bool {
	for _, row := range rows {
		if row.LowSample {
			return true
		}
	}
	return false
}

func markdownCell(value string) string {
	return strings.ReplaceAll(value, "|", "\\|")
}

// cliProviderLabel 取当前 CLI 运行配置的 provider 名（已按数据目录归一化）。
func cliProviderLabel() string {
	return string(resolveProvider(cfg.Provider, cfg.DataDir))
}

func providerTitle(provider string) string {
	switch Provider(provider) {
	case ProviderCodex:
		return "Codex"
	case ProviderOpenCode:
		return "OpenCode"
	case ProviderPi:
		return "Pi"
	case ProviderZcode:
		return "ZCode"
	case ProviderQoder:
		return "Qoder"
	case ProviderDsh:
		return "DeepSeek Harness"
	case ProviderAll:
		return "All Agents"
	default:
		return "Claude Code"
	}
}

func writeMarkdownInsights(w io.Writer, insights []string) {
	if len(insights) == 0 {
		return
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, tr("## 主要发现"))
	fmt.Fprintln(w)
	for _, insight := range insights {
		fmt.Fprintf(w, "- %s\n", insight)
	}
}

func formatRange(value TimeRangeInfo) string {
	if value.Preset == "custom" && value.Start != "" && value.End != "" {
		return value.Start + tr(" 至 ") + value.End
	}
	if value.Preset != "" {
		return value.Preset
	}
	return "all"
}

func formatInt(value int) string {
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	raw := strconv.Itoa(value)
	if len(raw) <= 3 {
		return sign + raw
	}
	out := make([]byte, 0, len(raw)+len(raw)/3)
	first := len(raw) % 3
	if first == 0 {
		first = 3
	}
	out = append(out, raw[:first]...)
	for i := first; i < len(raw); i += 3 {
		out = append(out, ',')
		out = append(out, raw[i:i+3]...)
	}
	return sign + string(out)
}

func formatCompactInt(value int) string {
	number := float64(value)
	switch {
	case value >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", number/1_000_000_000)
	case value >= 1_000_000:
		return fmt.Sprintf("%.1fM", number/1_000_000)
	case value >= 1_000:
		return fmt.Sprintf("%.1fk", number/1_000)
	default:
		return fmt.Sprintf("%d", value)
	}
}

func formatFailureRate(value float64) string {
	return strconv.FormatFloat(value, 'f', 1, 64)
}

// 源数据未提供缓存字段时显示 —，避免把“未上报”误读为 0。
func cacheReadValue(capabilities *ProviderCapabilities, value int) string {
	if capabilities != nil && !capabilities.CacheRead {
		return "—"
	}
	return formatCompactInt(value)
}

func cacheWriteValue(capabilities *ProviderCapabilities, value int) string {
	if capabilities != nil && !capabilities.CacheWrite {
		return "—"
	}
	return formatCompactInt(value)
}

func formatPercentage(value float64) string {
	return strconv.FormatFloat(value, 'f', 1, 64) + "%"
}

func formatCost(cny, usd float64) string {
	if usd > 0 {
		return formatUSD(usd)
	}
	return formatCNY(cny)
}

// formatCredits 渲染 Qoder 的积分口径（官方不下发 token，无法折算现金单价）。
func formatCredits(value float64) string {
	switch {
	case value >= 1000:
		return fmt.Sprintf("%.0f cr", value)
	case value >= 10:
		return fmt.Sprintf("%.1f cr", value)
	default:
		return fmt.Sprintf("%.2f cr", value)
	}
}

// writeContextEvidence 输出上下文压力证据，返回渲染出的行。
// 压缩代价来自 transcript 的 compact_boundary 行（Claude 与 Qoder 都写），
// 上下文构成占比来自 Qoder 状态库。
func contextEvidence(context *ContextAnalysisData) []string {
	if context == nil {
		return nil
	}
	lines := make([]string, 0, 4)
	if context.ContextCompactions > 0 {
		// messagesSummarized 只有 Qoder 写，Claude 的 compactMetadata 没这个字段；
		// 取不到就不渲染，避免"摘要 0 条消息"看起来像真实数据。
		summary := ""
		if context.CompactMessagesSummary > 0 {
			summary = fmt.Sprintf(tr("  摘要 %s 条消息"), formatInt(context.CompactMessagesSummary))
		}
		lines = append(lines, fmt.Sprintf(tr("上下文压缩: %s 次  释放 %s token  耗时 %s%s"),
			formatInt(context.ContextCompactions),
			formatCompactInt(context.CompactDroppedTokens),
			formatDurationMs(context.CompactDurationMs),
			summary))
	}
	if context.APIRequests > 0 {
		avg := int(context.TotalAPIRequestChars / int64(context.APIRequests))
		lines = append(lines, fmt.Sprintf(tr("API 请求体: %s 次  平均 %s 字符  最大 %s 字符（新版 Claude 记录，真实输入规模）"),
			formatInt(context.APIRequests), formatCompactInt(avg), formatCompactInt(context.MaxAPIRequestChars)))
	}
	if context.CompactMaxPreTokens > 0 {
		lines = append(lines, fmt.Sprintf(tr("单次压缩前最大上下文: %s token"), formatCompactInt(context.CompactMaxPreTokens)))
	}
	if line := formatContextCategoryShares(context.CategoryShares, 4); line != "" {
		lines = append(lines, tr("上下文构成: ")+line)
	}
	if context.PeakContextRatio > 0 {
		lines = append(lines, fmt.Sprintf(tr("上下文峰值占比: %.0f%%"), context.PeakContextRatio*100))
	}
	return lines
}

func writeContextEvidence(w io.Writer, context *ContextAnalysisData) {
	lines := contextEvidence(context)
	if len(lines) == 0 {
		return
	}
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w)
}

func formatUSD(value float64) string {
	switch {
	case value >= 1000:
		return fmt.Sprintf("$%.0f", value)
	case value >= 100:
		return fmt.Sprintf("$%.1f", value)
	case value >= 1:
		return fmt.Sprintf("$%.2f", value)
	default:
		return fmt.Sprintf("$%.3f", value)
	}
}

// formatCNY 格式化人民币成本（单位：元）：大数取整、小值保留小数位，便于阅读。
func formatCNY(value float64) string {
	switch {
	case value >= 1000:
		return fmt.Sprintf("¥%.0f", value)
	case value >= 100:
		return fmt.Sprintf("¥%.1f", value)
	case value >= 1:
		return fmt.Sprintf("¥%.2f", value)
	default:
		return fmt.Sprintf("¥%.3f", value)
	}
}

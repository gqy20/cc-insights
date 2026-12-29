package main

import (
	"sort"
	"strings"
	"time"
)

func buildDashboardDataWithFilter(filter AnalysisFilter) (*DashboardData, string, error) {
	return loadDashboardDataWithFilter(filter, buildDashboardData)
}

func applyDashboardFilter(data *DashboardData, filter AnalysisFilter) {
	if data == nil || !filter.hasDimensionFilter() {
		return
	}
	applyDimensionTimeSeries(data, filter)
	filterProjects(data, filter.Project)
	filterModels(data, filter.Model)
	filterTools(data, filter.Tool)
	filterFailures(data, filter)
	filterSessions(data, filter)
	filterCommands(data, filter.Family)
	filterCosts(data, filter)
	filterPerformance(data, filter)
	filterSkills(data, filter)
	filterAgents(data, filter.Session)
	applyPrecisionGuard(data, filter)
	recomputeDashboardTotals(data)
	data.Coverage = buildCoverage(filter)
}

func (filter AnalysisFilter) hasDimensionFilter() bool {
	return strings.TrimSpace(filter.Project) != "" ||
		strings.TrimSpace(filter.Session) != "" ||
		strings.TrimSpace(filter.Tool) != "" ||
		strings.TrimSpace(filter.Model) != "" ||
		strings.TrimSpace(filter.Category) != "" ||
		strings.TrimSpace(filter.Reason) != "" ||
		strings.TrimSpace(filter.Family) != ""
}

func buildCoverage(filter AnalysisFilter) map[string]CoverageInfo {
	if !filter.hasDimensionFilter() {
		return nil
	}
	coverage := map[string]CoverageInfo{}
	mark := func(status string, modules []string, reason string) {
		for _, module := range modules {
			if coveragePriority(status) < coveragePriority(coverage[module].Status) {
				continue
			}
			coverage[module] = CoverageInfo{Status: status, Reason: reason}
		}
	}

	mark("unavailable", []string{"workHoursChart"}, "当前筛选没有小时维度索引。")
	familyOnly := filter.Family != "" && filter.Project == "" && filter.Session == "" && filter.Tool == "" && filter.Model == "" && filter.Reason == "" && filter.Category == ""
	onlyModel := filter.Model != "" && filter.Project == "" && filter.Session == "" && filter.Tool == "" && filter.Reason == "" && filter.Category == "" && filter.Family == ""
	if familyOnly {
		mark("exact", []string{"commands"}, "基于 Bash 命令族聚合过滤。")
	} else if onlyModel {
		mark("exact", []string{"commands"}, "基于 Bash 命令 + 模型交叉索引重建。")
	} else {
		mark("unavailable", []string{"commands"}, "当前筛选没有 Slash 命令交叉维度索引。")
	}
	if filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
		mark("unavailable", []string{"runtimeTools"}, "当前筛选无法精确映射到 runtime debug 工具信号。")
	}
	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
		mark("unavailable", []string{"modelChart"}, "当前筛选没有可复用的模型分布索引。")
	}
	if filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Family != "" {
		mark("unavailable", []string{"projectChart", "costAnalysisChart"}, "当前筛选不能精确还原项目或成本归因。")
	}
	if filter.Project != "" {
		mark("unavailable", []string{"costAnalysisChart"}, "项目筛选下模型成本归因不完整。")
	}
	if filter.Project != "" || filter.Session != "" {
		mark("unavailable", []string{"toolModelFailureChart", "toolPerformanceChart"}, "项目或 session 筛选缺少工具维度精确索引。")
	}
	if filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Family != "" {
		mark("unavailable", []string{"sessionChart", "sessionAnalysisChart"}, "当前筛选不能精确还原 session 生命周期。")
	} else if onlyModel {
		mark("exact", []string{"sessionChart", "sessionAnalysisChart"}, "基于 session 内模型使用集合过滤（含用过该模型的混合会话）。")
	}
	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
		mark("unavailable", []string{"fileAnalysisChart", "agentChart"}, "当前筛选缺少该模块的交叉维度索引。")
	} else if onlyModel {
		mark("exact", []string{"fileAnalysisChart", "agentChart"}, "基于模型交叉索引重建（文件操作/agent 调用按模型归因）。")
	}
	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Model != "" || filter.Family != "" {
		mark("unavailable", []string{"eventHookChart", "skillAnalysisChart", "taskPlanChart"}, "该维度无模型归因锚点，按模型筛选不可用。")
	}
	if filter.Family != "" {
		mark("unavailable", []string{"failureReasonChart"}, "命令族筛选尚不能精确归因到失败原因。")
	}
	if isPreciseDailyFilter(filter) {
		mark("exact", []string{"dailyTrend", "weekdayChart"}, "基于每日运行时索引重建。")
	} else if isPreciseSessionDailyFilter(filter) {
		mark("exact", []string{"dailyTrend", "weekdayChart"}, "基于每日 Session 运行时索引重建。")
	} else if isPreciseProjectDailyFilter(filter) {
		mark("exact", []string{"dailyTrend", "weekdayChart"}, "基于每日项目运行时索引重建。")
	} else if isSingleProjectOrModelFilter(filter) {
		mark("exact", []string{"dailyTrend", "weekdayChart"}, "基于每日聚合索引重建。")
	} else {
		mark("unavailable", []string{"dailyTrend", "weekdayChart"}, "当前组合筛选还不能精确计算每日趋势。")
	}
	if filter.Project != "" || filter.Session != "" || (filter.Tool != "" && filter.Model != "") {
		mark("sample", []string{"failureReasonChart"}, "当前组合筛选使用失败样例下钻，不能代表完整总体。")
	} else if filter.Tool != "" || filter.Model != "" || filter.Reason != "" || filter.Category != "" {
		mark("exact", []string{"failureReasonChart"}, "基于失败原因聚合重新计算。")
	}
	if filter.Tool != "" || filter.Model != "" {
		mark("exact", []string{"toolModelFailureChart"}, "基于工具和模型聚合重新计算。")
	}
	if filter.Tool != "" || filter.Category != "" || filter.Model != "" {
		mark("exact", []string{"toolPerformanceChart"}, "基于工具性能样本过滤。")
	}
	return coverage
}

func coveragePriority(status string) int {
	switch status {
	case "unavailable":
		return 3
	case "sample":
		return 2
	case "exact":
		return 1
	default:
		return 0
	}
}

func isPreciseDailyFilter(filter AnalysisFilter) bool {
	if filter.Session != "" || filter.Family != "" || filter.Project != "" {
		return false
	}
	hasTool := filter.Tool != ""
	hasFailure := filter.Reason != "" || filter.Category != ""
	hasModel := filter.Model != ""
	active := 0
	for _, enabled := range []bool{hasTool, hasFailure, hasModel} {
		if enabled {
			active++
		}
	}
	return active == 1 || (hasModel && (hasTool != hasFailure))
}

func isPreciseSessionDailyFilter(filter AnalysisFilter) bool {
	if filter.Session == "" || filter.Family != "" {
		return false
	}
	hasTool := filter.Tool != ""
	hasFailure := filter.Reason != "" || filter.Category != ""
	hasModel := filter.Model != ""
	active := 0
	for _, enabled := range []bool{hasTool, hasFailure, hasModel} {
		if enabled {
			active++
		}
	}
	return active >= 1 && active <= 2 && !(hasTool && hasFailure)
}

func isPreciseProjectDailyFilter(filter AnalysisFilter) bool {
	if filter.Project == "" || filter.Session != "" || filter.Family != "" {
		return false
	}
	hasTool := filter.Tool != ""
	hasFailure := filter.Reason != "" || filter.Category != ""
	hasModel := filter.Model != ""
	active := 0
	for _, enabled := range []bool{hasTool, hasFailure, hasModel} {
		if enabled {
			active++
		}
	}
	return active >= 1 && active <= 2 && !(hasTool && hasFailure)
}

func isSingleProjectOrModelFilter(filter AnalysisFilter) bool {
	if filter.Session != "" || filter.Family != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" {
		return false
	}
	return (filter.Project != "") != (filter.Model != "")
}

func filterProjects(data *DashboardData, project string) {
	if project == "" || data.ProjectStats == nil {
		return
	}
	data.ProjectStats.Projects = filterSlice(data.ProjectStats.Projects, func(item ProjectStatItem) bool {
		return matchContains(project, item.Project)
	})
}

func applyDimensionTimeSeries(data *DashboardData, filter AnalysisFilter) {
	if applyRuntimeDailyTrend(data, filter) {
		return
	}
	if filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" || (filter.Project != "" && filter.Model != "") {
		clearUnscopedTimeSeries(data)
		if filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
			data.RuntimeTools = nil
		}
		return
	}
	if filter.Project == "" && filter.Model == "" {
		return
	}
	dates := append([]string(nil), data.DailyTrend.Dates...)
	counts := make([]int, 0, len(dates))
	weekdayStats := &WeekdayStats{WeekdayData: make([]WeekdayItem, 7)}
	for i := range weekdayStats.WeekdayData {
		weekdayStats.WeekdayData[i] = WeekdayItem{Weekday: i, WeekdayName: weekdayName(i)}
	}
	cache := dashboardRuntimeCache(data)
	if cache == nil {
		clearUnscopedTimeSeries(data)
		return
	}
	for _, date := range dates {
		day := cache.DailyStats[date]
		count := 0
		if day != nil {
			if filter.Project != "" {
				count = sumMatchingIntMap(day.ProjectCounts, filter.Project)
			} else if filter.Model != "" {
				count = sumMatchingIntMap(day.ModelCounts, filter.Model)
			}
		}
		counts = append(counts, count)
		if parsed, err := parseDateOnly(date); err == nil {
			weekday := (int(parsed.Weekday()) + 6) % 7
			weekdayStats.WeekdayData[weekday].MessageCount += count
		}
	}
	data.DailyTrend = DailyTrendData{Dates: dates, Counts: counts}
	data.WeekdayStats = weekdayStats
	data.HourlyCounts = map[string]int{}
	data.WorkHoursStats = nil
	if data.Sessions != nil {
		data.Sessions.PeakDate = ""
		data.Sessions.PeakCount = 0
		data.Sessions.ValleyDate = ""
		data.Sessions.ValleyCount = 0
		data.Sessions.DailySessionMap = map[string]int{}
	}
}

func applyRuntimeDailyTrend(data *DashboardData, filter AnalysisFilter) bool {
	cache := dashboardRuntimeCache(data)
	if cache == nil || (len(cache.DailyRuntime) == 0 && len(cache.DailyProjectRuntime) == 0 && len(cache.DailySessionRuntime) == 0) {
		return false
	}
	if filter.Family != "" || (filter.Tool == "" && filter.Reason == "" && filter.Category == "" && filter.Model == "") {
		return false
	}
	dates := append([]string(nil), data.DailyTrend.Dates...)
	if len(dates) == 0 {
		for date := range cache.DailyStats {
			dates = append(dates, date)
		}
		sort.Strings(dates)
	}
	counts := make([]int, 0, len(dates))
	weekdayStats := &WeekdayStats{WeekdayData: make([]WeekdayItem, 7)}
	for i := range weekdayStats.WeekdayData {
		weekdayStats.WeekdayData[i] = WeekdayItem{Weekday: i, WeekdayName: weekdayName(i)}
	}
	for _, date := range dates {
		count := dailyRuntimeCountForDate(cache, date, filter)
		counts = append(counts, count)
		if parsed, err := parseDateOnly(date); err == nil {
			weekday := (int(parsed.Weekday()) + 6) % 7
			weekdayStats.WeekdayData[weekday].MessageCount += count
		}
	}
	data.Commands = nil
	data.HourlyCounts = map[string]int{}
	data.DailyTrend = DailyTrendData{Dates: dates, Counts: counts}
	data.WeekdayStats = weekdayStats
	data.WorkHoursStats = nil
	if data.Sessions != nil {
		data.Sessions.PeakDate = ""
		data.Sessions.PeakCount = 0
		data.Sessions.ValleyDate = ""
		data.Sessions.ValleyCount = 0
		data.Sessions.DailySessionMap = map[string]int{}
	}
	return true
}

func dailyRuntimeCountForDate(cache *CacheFile, date string, filter AnalysisFilter) int {
	if filter.Session != "" {
		total := 0
		for sessionID, snapshot := range cache.DailySessionRuntime[date] {
			if matchContains(filter.Session, sessionID) {
				total += dailyRuntimeCount(snapshot, filter)
			}
		}
		return total
	}
	if filter.Project != "" {
		total := 0
		for project, snapshot := range cache.DailyProjectRuntime[date] {
			if matchContains(filter.Project, project) {
				total += dailyRuntimeCount(snapshot, filter)
			}
		}
		return total
	}
	return dailyRuntimeCount(cache.DailyRuntime[date], filter)
}

func dailyRuntimeCount(snapshot ProjectFileAggregate, filter AnalysisFilter) int {
	if filter.Model != "" && filter.Tool != "" {
		total := 0
		for _, item := range snapshot.ToolModelStats {
			if matchContains(filter.Model, item.Model) && matchToolFilter(filter.Tool, item.Tool) {
				total += item.CallCount
			}
		}
		return total
	}
	if filter.Model != "" && (filter.Reason != "" || filter.Category != "") {
		total := 0
		for _, item := range snapshot.FailureModelReasons {
			if matchContains(filter.Model, item.Model) && matchEqual(filter.Category, item.Category) && matchEqual(filter.Reason, item.Reason) {
				total += item.Count
			}
		}
		return total
	}
	if filter.Tool != "" {
		total := 0
		for _, item := range snapshot.ToolStats {
			if matchToolFilter(filter.Tool, item.Tool) {
				total += item.CallCount
			}
		}
		return total
	}
	if filter.Reason != "" || filter.Category != "" {
		total := 0
		for _, item := range snapshot.FailureReasons {
			if matchEqual(filter.Category, item.Category) && matchEqual(filter.Reason, item.Reason) {
				total += item.Count
			}
		}
		return total
	}
	if filter.Model != "" {
		total := 0
		for _, item := range snapshot.ModelUsage {
			if matchContains(filter.Model, item.Model) {
				total += item.Count
			}
		}
		return total
	}
	return 0
}

func clearUnscopedTimeSeries(data *DashboardData) {
	data.Commands = nil
	data.HourlyCounts = map[string]int{}
	data.DailyTrend = DailyTrendData{}
	data.WeekdayStats = nil
	data.WorkHoursStats = nil
	if data.Sessions != nil {
		data.Sessions.PeakDate = ""
		data.Sessions.PeakCount = 0
		data.Sessions.ValleyDate = ""
		data.Sessions.ValleyCount = 0
		data.Sessions.DailySessionMap = map[string]int{}
	}
}

func sumMatchingIntMap(items map[string]int, filter string) int {
	total := 0
	for key, value := range items {
		if matchContains(filter, key) {
			total += value
		}
	}
	return total
}

func parseDateOnly(value string) (time.Time, error) {
	return time.Parse("2006-01-02", value)
}

func filterModels(data *DashboardData, model string) {
	if model == "" {
		return
	}
	data.ModelUsage = filterSlice(data.ModelUsage, func(item ModelUsageItem) bool {
		return matchContains(model, item.Model)
	})
	if data.ToolAnalysis != nil {
		data.ToolAnalysis.ByModel = filterSlice(data.ToolAnalysis.ByModel, func(item ToolModelStatItem) bool {
			return matchContains(model, item.Model)
		})
	}
	if data.FailureAnalysis != nil {
		data.FailureAnalysis.ByModelReason = filterSlice(data.FailureAnalysis.ByModelReason, func(item FailureModelReasonStat) bool {
			return matchContains(model, item.Model)
		})
		data.FailureAnalysis.Samples = filterSlice(data.FailureAnalysis.Samples, func(item ToolFailureSample) bool {
			return matchContains(model, item.Model)
		})
	}
	// command: 按模型归因重建该模型的 Bash 命令主列表（不用跨模型总数）
	if data.CommandAnalysis != nil {
		data.CommandAnalysis.RepeatedFailures = filterSlice(data.CommandAnalysis.RepeatedFailures, func(r RepeatedCommandFailure) bool { return matchContains(model, r.Model) })
		data.CommandAnalysis.ByModel = filterSlice(data.CommandAnalysis.ByModel, func(item BashCommandModelStat) bool {
			return matchContains(model, item.Model)
		})
		data.CommandAnalysis.BashCommands = rebuildBashCommandsFromModel(data.CommandAnalysis.ByModel)
	}
	// file 操作: 按模型归因重建该模型的文件操作主列表
	if data.FileAnalysis != nil {
		data.FileAnalysis.ByModel = filterSlice(data.FileAnalysis.ByModel, func(item FileOperationModelStat) bool {
			return matchContains(model, item.Model)
		})
		if data.CommandAnalysis != nil {
			data.CommandAnalysis.FileOperations = rebuildFileOperationsFromModel(data.FileAnalysis.ByModel)
		}
	}
	// agent: 按模型归因过滤 agent 统计
	if data.AgentAnalysis != nil {
		data.AgentAnalysis.ByModel = filterSlice(data.AgentAnalysis.ByModel, func(item AgentModelStat) bool {
			return matchContains(model, item.Model)
		})
	}
}

// rebuildBashCommandsFromModel 把按模型归因的命令统计还原为 BashCommandStat 列表。
func rebuildBashCommandsFromModel(byModel []BashCommandModelStat) []BashCommandStat {
	out := make([]BashCommandStat, 0, len(byModel))
	for _, m := range byModel {
		out = append(out, BashCommandStat{
			CommandName:        m.CommandName,
			CallCount:          m.CallCount,
			SuccessCount:       m.SuccessCount,
			FailureCount:       m.FailureCount,
			UnattributedCount:  m.UnattributedCount,
			MissingResultCount: m.MissingResultCount,
			FailureRate:        m.FailureRate,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CallCount == out[j].CallCount {
			return out[i].CommandName < out[j].CommandName
		}
		return out[i].CallCount > out[j].CallCount
	})
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

// rebuildFileOperationsFromModel 把按模型归因的文件操作统计还原为 FileOperationStat 列表。
func rebuildFileOperationsFromModel(byModel []FileOperationModelStat) []FileOperationStat {
	out := make([]FileOperationStat, 0, len(byModel))
	for _, m := range byModel {
		out = append(out, FileOperationStat{
			Operation:          m.Operation,
			Path:               m.Path,
			CallCount:          m.CallCount,
			SuccessCount:       m.SuccessCount,
			FailureCount:       m.FailureCount,
			MissingResultCount: m.MissingResultCount,
			FailureRate:        m.FailureRate,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].FailureCount == out[j].FailureCount {
			if out[i].CallCount == out[j].CallCount {
				return out[i].Path < out[j].Path
			}
			return out[i].CallCount > out[j].CallCount
		}
		return out[i].FailureCount > out[j].FailureCount
	})
	if len(out) > 100 {
		out = out[:100]
	}
	return out
}

// sessionUsedModel 判断该 session 是否使用过指定模型（支持部分匹配）。
func sessionUsedModel(stat SessionAnalysisItem, model string) bool {
	for m := range stat.ModelsUsed {
		if matchContains(model, m) {
			return true
		}
	}
	return false
}

func filterTools(data *DashboardData, tool string) {
	if tool == "" {
		return
	}
	data.RuntimeTools = filterSlice(data.RuntimeTools, func(item RuntimeToolSignal) bool {
		return matchToolFilter(tool, item.Tool) || matchContains(tool, item.Server)
	})
	if data.ToolAnalysis != nil {
		data.ToolAnalysis.Tools = filterSlice(data.ToolAnalysis.Tools, func(item ToolStatItem) bool {
			return matchToolFilter(tool, item.Tool)
		})
		data.ToolAnalysis.ByModel = filterSlice(data.ToolAnalysis.ByModel, func(item ToolModelStatItem) bool {
			return matchToolFilter(tool, item.Tool)
		})
	}
	if data.CommandAnalysis != nil {
		data.CommandAnalysis.FileOperations = filterSlice(data.CommandAnalysis.FileOperations, func(item FileOperationStat) bool {
			return matchToolFilter(tool, item.Operation)
		})
	}
	if data.FailureAnalysis != nil {
		data.FailureAnalysis.ByToolReason = filterSlice(data.FailureAnalysis.ByToolReason, func(item FailureToolReasonStat) bool {
			return matchToolFilter(tool, item.Tool)
		})
		data.FailureAnalysis.Samples = filterSlice(data.FailureAnalysis.Samples, func(item ToolFailureSample) bool {
			return matchToolFilter(tool, item.Tool)
		})
	}
}

func filterFailures(data *DashboardData, filter AnalysisFilter) {
	if data.FailureAnalysis == nil {
		return
	}
	data.FailureAnalysis.ByReason = filterSlice(data.FailureAnalysis.ByReason, func(item FailureReasonStat) bool {
		return matchEqual(filter.Category, item.Category) && matchEqual(filter.Reason, item.Reason)
	})
	data.FailureAnalysis.ByToolReason = filterSlice(data.FailureAnalysis.ByToolReason, func(item FailureToolReasonStat) bool {
		return matchEqual(filter.Category, item.Category) && matchEqual(filter.Reason, item.Reason) && matchToolFilter(filter.Tool, item.Tool)
	})
	data.FailureAnalysis.ByModelReason = filterSlice(data.FailureAnalysis.ByModelReason, func(item FailureModelReasonStat) bool {
		return matchEqual(filter.Category, item.Category) && matchEqual(filter.Reason, item.Reason) && matchContains(filter.Model, item.Model)
	})
	data.FailureAnalysis.Samples = filterSlice(data.FailureAnalysis.Samples, func(item ToolFailureSample) bool {
		return matchFailureSample(item, cliInspectFailureFilter{
			Reason:   filter.Reason,
			Category: filter.Category,
			Tool:     filter.Tool,
			Model:    filter.Model,
			Project:  filter.Project,
			Session:  filter.Session,
		})
	})
	data.FailureAnalysis.TotalFailures = sumFailureReasons(data.FailureAnalysis.ByReason)
}

func filterSessions(data *DashboardData, filter AnalysisFilter) {
	if data.SessionAnalysis == nil {
		return
	}
	sf := cliSessionReportFilter{Session: filter.Session, Project: filter.Project}
	data.SessionAnalysis.Sessions = filterSessionItems(data.SessionAnalysis.Sessions, sf)
	data.SessionAnalysis.TopFailures = filterSessionItems(data.SessionAnalysis.TopFailures, sf)
	data.SessionAnalysis.LongRunning = filterSessionItems(data.SessionAnalysis.LongRunning, sf)
	if filter.Model != "" {
		data.SessionAnalysis.Sessions = filterSlice(data.SessionAnalysis.Sessions, func(item SessionAnalysisItem) bool {
			return sessionUsedModel(item, filter.Model)
		})
		data.SessionAnalysis.TopFailures = filterSlice(data.SessionAnalysis.TopFailures, func(item SessionAnalysisItem) bool {
			return sessionUsedModel(item, filter.Model)
		})
		data.SessionAnalysis.LongRunning = filterSlice(data.SessionAnalysis.LongRunning, func(item SessionAnalysisItem) bool {
			return sessionUsedModel(item, filter.Model)
		})
	}
	if filter.Session != "" {
		data.SessionAnalysis.QueueOperations = nil
	}
	if data.Sessions != nil {
		data.Sessions.TotalSessions = len(data.SessionAnalysis.Sessions)
	}
	if data.TaskPlanAnalysis != nil {
		data.TaskPlanAnalysis.ReminderSummary.TopTaskSessions = filterReminderSessions(data.TaskPlanAnalysis.ReminderSummary.TopTaskSessions, sf)
		data.TaskPlanAnalysis.ReminderSummary.TopTodoSessions = filterReminderSessions(data.TaskPlanAnalysis.ReminderSummary.TopTodoSessions, sf)
	}
}

func filterCommands(data *DashboardData, family string) {
	if family == "" || data.CommandAnalysis == nil {
		return
	}
	data.CommandAnalysis.BashFamilies = filterCommandFamilies(data.CommandAnalysis.BashFamilies, family)
	data.CommandAnalysis.BashCommands = filterSlice(data.CommandAnalysis.BashCommands, func(item BashCommandStat) bool {
		return strings.Contains(strings.ToLower(item.CommandName), strings.ToLower(family)) ||
			strings.Contains(strings.ToLower(item.SampleCommand), strings.ToLower(family))
	})
	data.CommandAnalysis.RepeatedFailures = filterSlice(data.CommandAnalysis.RepeatedFailures, func(r RepeatedCommandFailure) bool { return matchContains(family, r.Command) })
	data.CommandAnalysis.RiskyCommands = filterSlice(data.CommandAnalysis.RiskyCommands, func(item BashCommandStat) bool {
		return strings.Contains(strings.ToLower(item.CommandName), strings.ToLower(family)) ||
			strings.Contains(strings.ToLower(item.SampleCommand), strings.ToLower(family))
	})
}

func filterCosts(data *DashboardData, filter AnalysisFilter) {
	if data.CostAnalysis == nil {
		return
	}
	data.CostAnalysis.ByProject = filterCostProjects(data.CostAnalysis.ByProject, filter.Project)
	data.CostAnalysis.ByModel = filterCostModels(data.CostAnalysis.ByModel, filter.Model)
	data.CostAnalysis.BySession = filterSlice(data.CostAnalysis.BySession, func(item CostSessionStat) bool {
		return matchContains(filter.Session, item.SessionID) &&
			matchContains(filter.Project, item.Project) &&
			matchContains(filter.Model, item.Model)
	})
	recomputeCostTotals(data.CostAnalysis)
}

func filterPerformance(data *DashboardData, filter AnalysisFilter) {
	if data.ToolPerformance == nil {
		return
	}
	data.ToolPerformance.ByCategory = filterSlice(data.ToolPerformance.ByCategory, func(item ToolPerfCategoryItem) bool {
		return matchToolFilter(filter.Tool, item.BaseTool) &&
			matchContains(filter.Category, item.Category)
	})
	data.ToolPerformance.SlowestCalls = filterSlice(data.ToolPerformance.SlowestCalls, func(item ToolSlowCallItem) bool {
		return matchToolFilter(filter.Tool, item.Tool) &&
			matchContains(filter.Category, item.Category) &&
			matchContains(filter.Project, item.Project) &&
			matchEqual(filter.Session, item.SessionID) &&
			matchContains(filter.Model, item.Model)
	})
	recomputeToolPerformanceTotals(data.ToolPerformance)
}

func filterSkills(data *DashboardData, filter AnalysisFilter) {
	if data.SkillAnalysis == nil {
		return
	}
	if filter.Project != "" {
		data.SkillAnalysis.ByProject = filterSlice(data.SkillAnalysis.ByProject, func(item SkillProjectStat) bool {
			return matchContains(filter.Project, item.Project)
		})
	}
	if filter.Model != "" {
		data.SkillAnalysis.ByModel = filterSlice(data.SkillAnalysis.ByModel, func(item SkillModelStat) bool {
			return matchContains(filter.Model, item.Model)
		})
	}
	if filter.Tool != "" {
		data.SkillAnalysis.SessionAssociatedTools = filterSlice(data.SkillAnalysis.SessionAssociatedTools, func(item SkillSessionToolStat) bool {
			return matchToolFilter(filter.Tool, item.Tool)
		})
	}
}

func filterAgents(data *DashboardData, session string) {
	if session == "" || data.AgentAnalysis == nil {
		return
	}
	data.AgentAnalysis.Agents = filterSlice(data.AgentAnalysis.Agents, func(item AgentStatItem) bool {
		return matchContains(session, item.AgentID)
	})
}

func applyPrecisionGuard(data *DashboardData, filter AnalysisFilter) {
	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
		data.Commands = nil
		data.HourlyCounts = map[string]int{}
		data.WorkHoursStats = nil
		data.RuntimeTools = filterRuntimeToolsForPrecision(data.RuntimeTools, filter)
	}

	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
		data.ModelUsage = nil
	}
	if filter.Model != "" {
		rebuildToolTotalsFromByModel(data.ToolAnalysis)
	}

	if filter.Project != "" || filter.Session != "" {
		data.ToolAnalysis = nil
		data.ToolPerformance = nil
	}
	if filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Family != "" {
		data.ProjectStats = nil
	}
	if filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Family != "" {
		data.CostAnalysis = nil
	}
	if filter.Project != "" && data.CostAnalysis != nil {
		data.CostAnalysis.ByModel = nil
	}
	if filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Family != "" {
		data.SessionAnalysis = nil
		data.Sessions = nil
	}
	// file/agent 已有模型交叉索引，仅 model 筛选时保留（由 filterModels 重建主列表）
	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Family != "" {
		data.FileAnalysis = nil
		data.AgentAnalysis = nil
	}
	// event/skill/taskplan 无模型归因锚点，任何维度筛选都清空
	if filter.Project != "" || filter.Tool != "" || filter.Reason != "" || filter.Category != "" || filter.Session != "" || filter.Model != "" || filter.Family != "" {
		data.EventAnalysis = nil
		data.SkillAnalysis = nil
		data.TaskPlanAnalysis = nil
		normalizeFailureAnalysis(data, filter)
	}
}

func filterRuntimeToolsForPrecision(items []RuntimeToolSignal, filter AnalysisFilter) []RuntimeToolSignal {
	if filter.Tool == "" {
		return nil
	}
	return filterSlice(items, func(item RuntimeToolSignal) bool {
		return matchToolFilter(filter.Tool, item.Tool) || matchContains(filter.Tool, item.Server)
	})
}

func rebuildToolTotalsFromByModel(analysis *ToolAnalysisData) {
	if analysis == nil || len(analysis.ByModel) == 0 {
		return
	}
	byTool := map[string]ToolStatItem{}
	for _, item := range analysis.ByModel {
		current := byTool[item.Tool]
		current.Tool = item.Tool
		current.CallCount += item.CallCount
		current.SuccessCount += item.SuccessCount
		current.FailureCount += item.FailureCount
		current.MissingResultCount += item.MissingResultCount
		byTool[item.Tool] = current
	}
	analysis.Tools = analysis.Tools[:0]
	for _, item := range byTool {
		if item.CallCount > 0 {
			item.FailureRate = float64(item.FailureCount) / float64(item.CallCount) * 100
		}
		analysis.Tools = append(analysis.Tools, item)
	}
	sortToolStats(analysis.Tools)
}

func rebuildFailureBreakdownsFromSamples(analysis *FailureAnalysisData) {
	if analysis == nil {
		return
	}
	counts := map[string]int{}
	for _, s := range analysis.Samples {
		if s.Nature != "" {
			counts[s.Nature]++
		}
	}
	analysis.ByNature = topNameCounts(counts, 0)
	reasons := map[string]FailureReasonStat{}
	toolReasons := map[string]FailureToolReasonStat{}
	modelReasons := map[string]FailureModelReasonStat{}
	for _, sample := range analysis.Samples {
		category := nonEmpty(sample.Category, "unknown")
		reason := nonEmpty(sample.Reason, sample.Kind)
		reasonKey := category + "\x00" + reason
		reasonItem := reasons[reasonKey]
		reasonItem.Category = category
		reasonItem.Reason = reason
		reasonItem.Count++
		reasons[reasonKey] = reasonItem

		toolKey := sample.Tool + "\x00" + reasonKey
		toolItem := toolReasons[toolKey]
		toolItem.Tool = nonEmpty(sample.Tool, "unknown")
		toolItem.Category = category
		toolItem.Reason = reason
		toolItem.Count++
		toolReasons[toolKey] = toolItem

		modelKey := sample.Model + "\x00" + reasonKey
		modelItem := modelReasons[modelKey]
		modelItem.Model = nonEmpty(sample.Model, "unknown")
		modelItem.Category = category
		modelItem.Reason = reason
		modelItem.Count++
		modelReasons[modelKey] = modelItem
	}
	analysis.ByReason = analysis.ByReason[:0]
	for _, item := range reasons {
		analysis.ByReason = append(analysis.ByReason, item)
	}
	analysis.ByToolReason = analysis.ByToolReason[:0]
	for _, item := range toolReasons {
		analysis.ByToolReason = append(analysis.ByToolReason, item)
	}
	analysis.ByModelReason = analysis.ByModelReason[:0]
	for _, item := range modelReasons {
		analysis.ByModelReason = append(analysis.ByModelReason, item)
	}
	sortFailureBreakdowns(analysis)
	analysis.TotalFailures = len(analysis.Samples)
}

func normalizeFailureAnalysis(data *DashboardData, filter AnalysisFilter) {
	analysis := data.FailureAnalysis
	if analysis == nil {
		return
	}
	if filter.Family != "" {
		data.FailureAnalysis = nil
		return
	}
	analysis.ByNature = natureCounts(analysis.FailureNatures, filter)
	if filter.Project != "" || filter.Session != "" || (filter.Tool != "" && filter.Model != "") {
		rebuildFailureBreakdownsFromSamples(analysis)
		return
	}
	if filter.Tool != "" {
		rebuildFailureBreakdownsFromToolReasons(analysis)
		return
	}
	if filter.Model != "" {
		rebuildFailureBreakdownsFromModelReasons(analysis)
		return
	}
	sortFailureBreakdowns(analysis)
	analysis.TotalFailures = sumFailureReasons(analysis.ByReason)
}

func rebuildFailureBreakdownsFromToolReasons(analysis *FailureAnalysisData) {
	reasons := map[string]FailureReasonStat{}
	total := 0
	for _, item := range analysis.ByToolReason {
		key := item.Category + "\x00" + item.Reason
		reason := reasons[key]
		reason.Category = item.Category
		reason.Reason = item.Reason
		reason.Count += item.Count
		reasons[key] = reason
		total += item.Count
	}
	analysis.ByReason = analysis.ByReason[:0]
	for _, item := range reasons {
		analysis.ByReason = append(analysis.ByReason, item)
	}
	analysis.ByModelReason = nil
	sortFailureBreakdowns(analysis)
	analysis.TotalFailures = total
}

func rebuildFailureBreakdownsFromModelReasons(analysis *FailureAnalysisData) {
	reasons := map[string]FailureReasonStat{}
	total := 0
	for _, item := range analysis.ByModelReason {
		key := item.Category + "\x00" + item.Reason
		reason := reasons[key]
		reason.Category = item.Category
		reason.Reason = item.Reason
		reason.Count += item.Count
		reasons[key] = reason
		total += item.Count
	}
	analysis.ByReason = analysis.ByReason[:0]
	for _, item := range reasons {
		analysis.ByReason = append(analysis.ByReason, item)
	}
	analysis.ByToolReason = nil
	sortFailureBreakdowns(analysis)
	analysis.TotalFailures = total
}

func sortFailureBreakdowns(analysis *FailureAnalysisData) {
	sort.SliceStable(analysis.ByReason, func(i, j int) bool {
		return analysis.ByReason[i].Count > analysis.ByReason[j].Count
	})
	sort.SliceStable(analysis.ByToolReason, func(i, j int) bool {
		return analysis.ByToolReason[i].Count > analysis.ByToolReason[j].Count
	})
	sort.SliceStable(analysis.ByModelReason, func(i, j int) bool {
		return analysis.ByModelReason[i].Count > analysis.ByModelReason[j].Count
	})
}

func recomputeDashboardTotals(data *DashboardData) {
	if data.ProjectStats != nil {
		totalMessages := 0
		totalSessions := 0
		for _, item := range data.ProjectStats.Projects {
			totalMessages += item.MessageCount
			totalSessions += item.SessionCount
		}
		if len(data.ProjectStats.Projects) > 0 {
			data.ProjectStats.TotalMessages = totalMessages
			data.ProjectStats.TotalSessions = totalSessions
		}
	}
	if data.ToolAnalysis != nil {
		totalCalls := 0
		totalFailures := 0
		missing := 0
		for _, item := range data.ToolAnalysis.Tools {
			totalCalls += item.CallCount
			totalFailures += item.FailureCount
			missing += item.MissingResultCount
		}
		if len(data.ToolAnalysis.Tools) > 0 {
			data.ToolAnalysis.TotalCalls = totalCalls
			data.ToolAnalysis.TotalFailures = totalFailures
			data.ToolAnalysis.MissingResults = missing
		}
	}
	if data.FailureAnalysis != nil {
		data.FailureAnalysis.TotalFailures = sumFailureReasons(data.FailureAnalysis.ByReason)
	}
}

func recomputeCostTotals(cost *CostAnalysisData) {
	totals := TokenUsageBreakdown{}
	cacheInputTotal := 0
	for _, item := range cost.BySession {
		totals.RequestCount += item.RequestCount
		totals.InputTokens += item.InputTokens
		totals.OutputTokens += item.OutputTokens
		totals.CacheReadInputTokens += item.CacheReadTokens
		totals.CacheCreationInputTokens += item.CacheCreationTokens
		cacheInputTotal += item.CacheInputTokens
		totals.TotalTokens += item.TotalTokens
	}
	if totals.TotalTokens == 0 {
		cacheInputTotal = 0
		for _, item := range cost.ByModel {
			totals.RequestCount += item.RequestCount
			totals.InputTokens += item.InputTokens
			totals.OutputTokens += item.OutputTokens
			totals.CacheReadInputTokens += item.CacheReadTokens
			totals.CacheCreationInputTokens += item.CacheCreationTokens
			cacheInputTotal += item.CacheInputTokens
			totals.ServerToolUseRequests += item.ServerToolUseRequests
			totals.TotalTokens += item.TotalTokens
		}
	}
	if cacheInputTotal > 0 {
		totals.CacheReadRatio = float64(totals.CacheReadInputTokens) / float64(cacheInputTotal) * 100
	}
	if totals.TotalTokens > 0 {
		cost.Totals = totals
	}
	cost.Context = nil
}

func recomputeToolPerformanceTotals(tp *ToolPerformanceData) {
	tp.TotalPairedCalls, tp.TotalErrors = 0, 0
	tp.ResidentCount, tp.ResidentDurationMs = 0, 0
	tp.OverallErrorRate, tp.OverallAvgDuration = 0, 0
	var totalDuration int64
	for _, item := range tp.ByCategory {
		tp.TotalPairedCalls += item.CallCount - item.MissingCount
		tp.TotalErrors += item.ErrorCount
		tp.ResidentCount += item.ResidentCount
		tp.ResidentDurationMs += item.ResidentDurationMs
		totalDuration += item.TotalDurationMs
	}
	if tp.TotalPairedCalls > 0 {
		tp.OverallErrorRate = float64(tp.TotalErrors) / float64(tp.TotalPairedCalls) * 100
	}
	if timed := tp.TotalPairedCalls - tp.ResidentCount; timed > 0 {
		tp.OverallAvgDuration = float64(totalDuration) / float64(timed)
	}
}

func sumFailureReasons(items []FailureReasonStat) int {
	total := 0
	for _, item := range items {
		total += item.Count
	}
	return total
}

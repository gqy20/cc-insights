package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// APIResponse API 响应结构
type APIResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

var providerCachePool = struct {
	sync.RWMutex
	items      map[string]*CacheFile
	loading    map[string]*providerCacheLoad
	refreshing map[string]bool
}{
	items:      make(map[string]*CacheFile),
	loading:    make(map[string]*providerCacheLoad),
	refreshing: make(map[string]bool),
}

type providerCacheLoad struct {
	done  chan struct{}
	cache *CacheFile
	err   error
}

// DashboardData Dashboard 数据
type DashboardData struct {
	Timestamp        string                  `json:"timestamp"`
	Provider         string                  `json:"provider"`
	TimeRange        TimeRangeInfo           `json:"time_range"`
	Commands         []CommandStats          `json:"commands"`
	HourlyCounts     map[string]int          `json:"hourly_counts"`
	DailyTrend       DailyTrendData          `json:"daily_trend"`
	RuntimeTools     []RuntimeToolSignal     `json:"runtime_tools"`
	Sessions         *SessionStats           `json:"sessions"`
	ProjectStats     *ProjectStatsData       `json:"project_stats,omitempty"`
	WeekdayStats     *WeekdayStats           `json:"weekday_stats,omitempty"`
	ModelUsage       []ModelUsageItem        `json:"model_usage,omitempty"`
	WorkHoursStats   *WorkHoursStats         `json:"work_hours_stats,omitempty"`
	ToolAnalysis     *ToolAnalysisData       `json:"tool_analysis,omitempty"`
	SkillAnalysis    *SkillAnalysisData      `json:"skill_analysis,omitempty"`
	EventAnalysis    *EventAnalysisData      `json:"event_analysis,omitempty"`
	AgentAnalysis    *AgentAnalysisData      `json:"agent_analysis,omitempty"`
	CommandAnalysis  *CommandAnalysisData    `json:"command_analysis,omitempty"`
	CostAnalysis     *CostAnalysisData       `json:"cost_analysis,omitempty"`
	FailureAnalysis  *FailureAnalysisData    `json:"failure_analysis,omitempty"`
	SessionAnalysis  *SessionAnalysisData    `json:"session_analysis,omitempty"`
	FileAnalysis     *FileAnalysisData       `json:"file_analysis,omitempty"`
	TaskPlanAnalysis *TaskPlanAnalysisData   `json:"task_plan_analysis,omitempty"`
	ToolPerformance  *ToolPerformanceData    `json:"tool_performance,omitempty"`
	Capabilities     *ProviderCapabilities   `json:"provider_capabilities,omitempty"`
	Coverage         map[string]CoverageInfo `json:"coverage,omitempty"`
	RuntimeCache     *CacheFile              `json:"-"`
}

type CoverageInfo struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// TimeRangeInfo 时间范围信息
type TimeRangeInfo struct {
	Preset string `json:"preset"`
	Start  string `json:"start,omitempty"`
	End    string `json:"end,omitempty"`
}

// DailyTrendData 每日趋势数据
type DailyTrendData struct {
	Dates          []string  `json:"dates"`
	Counts         []int     `json:"counts"`
	CacheRead      []int     `json:"cache_read,omitempty"`
	CacheWrite     []int     `json:"cache_write,omitempty"`
	CacheReadRatio []float64 `json:"cache_read_ratio,omitempty"`
}

type dailyCacheSums struct {
	read  int
	write int
	input int
}

// applyDailyCache 按已排序的 Dates 对齐日级缓存序列（缺失日期补 0）。
func applyDailyCache(trend *DailyTrendData, sums map[string]dailyCacheSums) {
	trend.CacheRead = make([]int, len(trend.Dates))
	trend.CacheWrite = make([]int, len(trend.Dates))
	trend.CacheReadRatio = make([]float64, len(trend.Dates))
	for i, date := range trend.Dates {
		value := sums[date]
		trend.CacheRead[i] = value.read
		trend.CacheWrite[i] = value.write
		if value.input > 0 {
			trend.CacheReadRatio[i] = float64(value.read) / float64(value.input) * 100
		}
	}
}

// handleDataAPI 处理数据 API 请求
func handleDataAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	// P1: 60秒超时保护，防止慢请求长时间占用连接
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	filter, err := parseAnalysisFilter(r)
	if err != nil {
		sendError(w, err.Error())
		return
	}

	// 使用 channel + select 实现超时控制
	type result struct {
		data *DashboardData
		err  error
	}
	resultCh := make(chan result, 1)

	go func() {
		data, source, err := buildDashboardDataWithFilter(filter)

		if err == nil {
			maybeValidateDashboardData(source, data)
		}

		resultCh <- result{data: data, err: err}
	}()

	// 等待结果或超时
	select {
	case <-ctx.Done():
		// 超时或客户端断开
		http.Error(w, `{"success":false,"error":"请求超时（数据处理超过60秒），请缩小时间范围后重试"}`, http.StatusRequestTimeout)
		return
	case res := <-resultCh:
		if res.err != nil {
			sendError(w, res.err.Error())
			return
		}
		capabilities := requestLocale(r).providerCapabilitiesFor(res.data.Provider)
		res.data.Capabilities = &capabilities
		sendJSON(w, APIResponse{
			Success: true,
			Data:    res.data,
		})
	}
}

// buildDataFromCache 从指定缓存数据构建 API 响应。
func buildDataFromCache(cache *CacheFile, tf TimeFilter, preset string) (*DashboardData, error) {
	if cache == nil {
		return nil, fmt.Errorf("缓存未初始化")
	}
	startedAt := time.Now()

	type historyResult struct {
		commands []CommandStats
	}
	historyCh := make(chan historyResult, 1)
	go func() {
		cmdStats, _, _ := safeParseHistoryConcurrent(tf)
		historyCh <- historyResult{commands: cmdStats}
	}()

	// 确定查询时间范围
	var start, end time.Time
	if tf.Start != nil {
		start = *tf.Start
	}
	if tf.End != nil {
		end = *tf.End
	}

	// 从缓存查询时间范围数据
	queryStartedAt := time.Now()
	cache, err := cache.materialize(blockQuery{window: TimeRange{Start: start, End: end}})
	if err != nil {
		return nil, err
	}
	cached := cache.QueryByTimeRange(start, end)
	if cached.Provider == "" {
		cached.Provider = cache.Provider
	}
	queryDuration := time.Since(queryStartedAt)

	runtimeTools := runtimeToolsFromCache(cached)
	dailyTrend, sessionStats := dailyTrendAndSessionsFromCache(cached)
	hourlyCountsMap, workHoursStats := hourlyAndWorkHoursFromCache(cached)

	projects := make([]ProjectStatItem, 0, len(cached.ProjectStats))
	for _, stats := range cached.ProjectStats {
		projects = append(projects, *stats)
	}
	sortProjectStats(projects)

	weekdayStats := &WeekdayStats{
		WeekdayData: make([]WeekdayItem, 7),
	}
	for i, ws := range cached.WeekdayStats {
		weekdayStats.WeekdayData[i] = ws
	}

	modelUsage := modelUsageItemsFromCache(cached)

	toolAnalysis := buildToolAnalysisFromCache(cached)
	skillAnalysis := cloneSkillAnalysis(cached.SkillAnalysis)
	eventAnalysis := cloneEventAnalysis(cached.EventAnalysis)
	agentAnalysis := cloneAgentAnalysis(cached.AgentAnalysis)
	commandAnalysis := cloneCommandAnalysis(cached.CommandAnalysis)
	costAnalysis := cloneCostAnalysis(cached.CostAnalysis)
	failureAnalysis := cloneFailureAnalysis(cached.FailureAnalysis)
	sessionAnalysis := cloneSessionAnalysis(cached.SessionAnalysis)
	if sessionAnalysis != nil {
		// Sessions 列表被截到 Top-100，优先用未截断的真实总数。
		sessionStats.TotalSessions = sessionAnalysis.TotalSessions
		if sessionStats.TotalSessions == 0 {
			sessionStats.TotalSessions = len(sessionAnalysis.Sessions)
		}
	}
	fileAnalysis := cloneFileAnalysis(cached.FileAnalysis)
	taskPlanAnalysis := cloneTaskPlanAnalysis(cached.TaskPlanAnalysis)
	toolPerformance := cloneToolPerformance(cached.ToolPerformance)

	cmdStats := (<-historyCh).commands
	data := &DashboardData{
		Timestamp:        time.Now().Format("2006-01-02 15:04:05"),
		Provider:         firstNonEmpty(cached.Provider, string(resolveProvider(cfg.Provider, cfg.DataDir))),
		TimeRange:        buildTimeRangeInfo(tf, preset),
		Commands:         cmdStats,
		HourlyCounts:     hourlyCountsMap,
		DailyTrend:       dailyTrend,
		RuntimeTools:     runtimeTools,
		Sessions:         sessionStats,
		ProjectStats:     buildProjectStatsData(projects, cached.TotalMessages, sessionStats, sessionAnalysis),
		WeekdayStats:     weekdayStats,
		ModelUsage:       modelUsage,
		WorkHoursStats:   workHoursStats,
		ToolAnalysis:     toolAnalysis,
		SkillAnalysis:    skillAnalysis,
		EventAnalysis:    eventAnalysis,
		AgentAnalysis:    agentAnalysis,
		CommandAnalysis:  commandAnalysis,
		CostAnalysis:     costAnalysis,
		FailureAnalysis:  failureAnalysis,
		SessionAnalysis:  sessionAnalysis,
		FileAnalysis:     fileAnalysis,
		TaskPlanAnalysis: taskPlanAnalysis,
		ToolPerformance:  toolPerformance,
		RuntimeCache:     cache,
	}
	provider := firstNonEmpty(data.Provider, string(resolveProvider(cfg.Provider, cfg.DataDir)))
	capabilities := providerCapabilitiesFor(provider)
	data.Capabilities = &capabilities
	Debug("缓存数据组装完成",
		"preset", preset,
		"query_duration", queryDuration.Round(time.Millisecond),
		"total_duration", time.Since(startedAt).Round(time.Millisecond),
		"messages", cached.TotalMessages,
	)
	decorateQoderModels(data)
	return data, nil
}

// buildDataFromParsing 通过实时解析构建 API 响应（优雅降级版）
// P0: 任何单个数据源失败不会导致整体失败，返回部分数据
func buildDataFromParsing(tf TimeFilter, preset string) (*DashboardData, error) {
	// P1 优化: 三大数据源并行解析（history / projects / debug 独立运行）
	var cmdStats []CommandStats
	var hourlyCountsMap map[string]int
	var aggregate *ProjectAggregate
	var toolStats []RuntimeToolSignal
	var taskAnalysis *TaskAnalysisData

	var wg sync.WaitGroup
	wg.Add(4)

	// 1. history.jsonl 解析（独立）
	go func() {
		defer wg.Done()
		var hc map[string]int
		cmdStats, hc, _ = safeParseHistoryConcurrent(tf)
		hourlyCountsMap = hc
	}()

	// 2. projects/*.jsonl 解析（独立，~22s 瓶颈）
	go func() {
		defer wg.Done()
		aggregate, _ = safeParseProjectsOnce(tf)
	}()

	// 3. debug/*.txt 解析（独立）
	go func() {
		defer wg.Done()
		toolStats, _ = safeParseDebugLogs(tf)
	}()

	// 4. tasks/ 目录扫描（M4: task_plan_analysis）
	go func() {
		defer wg.Done()
		taskAnalysis, _ = safeParseTasksOnce(tf)
	}()

	wg.Wait()

	// M4: 合并 task 分析结果到 aggregate
	if taskAnalysis != nil && aggregate != nil {
		if aggregate.TaskPlanAnalysis == nil {
			aggregate.TaskPlanAnalysis = &TaskPlanAnalysisData{}
		}
		aggregate.TaskPlanAnalysis.Tasks = *taskAnalysis
	}

	// SessionStats 从已解析的 aggregate 中提取（P0，依赖 projects结果）
	sessionStats, _ := extractSessionStatsFromAggregate(aggregate)

	dailyTrend := dailyTrendFromActivity(aggregate.DailyActivityList, aggregate.DailyRuntime)
	hourlyCountsMap = hourlyCountsFromItems(aggregate.HourlyData)
	projectStatsData := buildProjectStatsData(aggregate.Projects, 0, sessionStats, aggregate.SessionAnalysis)

	data := &DashboardData{
		Timestamp:        time.Now().Format("2006-01-02 15:04:05"),
		Provider:         string(resolveProvider(cfg.Provider, cfg.DataDir)),
		TimeRange:        buildTimeRangeInfo(tf, preset),
		Commands:         cmdStats,
		HourlyCounts:     hourlyCountsMap,
		DailyTrend:       dailyTrend,
		RuntimeTools:     toolStats,
		Sessions:         sessionStats,
		ProjectStats:     projectStatsData,
		WeekdayStats:     aggregate.WeekdayStats,
		ModelUsage:       aggregate.ModelUsageList,
		WorkHoursStats:   aggregate.WorkHoursStats,
		ToolAnalysis:     aggregate.ToolAnalysis,
		SkillAnalysis:    aggregate.SkillAnalysis,
		EventAnalysis:    aggregate.EventAnalysis,
		AgentAnalysis:    aggregate.AgentAnalysis,
		CommandAnalysis:  aggregate.CommandAnalysis,
		CostAnalysis:     aggregate.CostAnalysis,
		FailureAnalysis:  aggregate.FailureAnalysis,
		SessionAnalysis:  aggregate.SessionAnalysis,
		FileAnalysis:     aggregate.FileAnalysis,
		TaskPlanAnalysis: aggregate.TaskPlanAnalysis,
		ToolPerformance:  aggregate.ToolPerformance,
	}
	capabilities := providerCapabilitiesFor(data.Provider)
	data.Capabilities = &capabilities
	decorateQoderModels(data)
	return data, nil
}

func buildTimeRangeInfo(tf TimeFilter, preset string) TimeRangeInfo {
	rangeInfo := TimeRangeInfo{Preset: preset}
	if tf.Start != nil {
		rangeInfo.Start = tf.Start.Format("2006-01-02")
	}
	if tf.End != nil {
		rangeInfo.End = tf.End.Format("2006-01-02")
	}
	return rangeInfo
}

func runtimeToolsFromCache(cache *CacheFile) []RuntimeToolSignal {
	runtimeTools := make([]RuntimeToolSignal, 0, len(cache.RuntimeToolSignals))
	for key, count := range cache.RuntimeToolSignals {
		server := "unknown"
		tool := key
		if idx := strings.Index(key, "::"); idx > 0 {
			server = key[:idx]
			tool = key[idx+2:]
		}
		runtimeTools = append(runtimeTools, RuntimeToolSignal{
			Tool:   tool,
			Server: server,
			Count:  count,
		})
	}
	sortRuntimeToolSignals(runtimeTools)
	return runtimeTools
}

func dailyTrendAndSessionsFromCache(cache *CacheFile) (DailyTrendData, *SessionStats) {
	dates := make([]string, 0, len(cache.DailyStats))
	counts := make([]int, 0, len(cache.DailyStats))
	dailySessionMap := make(map[string]int, len(cache.DailyStats))
	peakDate, peakCount := "", 0
	valleyDate, valleyCount := "", 0
	for date, dayStats := range cache.DailyStats {
		dates = append(dates, date)
		counts = append(counts, dayStats.MessageCount)

		sessionCount := dayStats.SessionCount
		dailySessionMap[date] = sessionCount
		if sessionCount > peakCount {
			peakCount = sessionCount
			peakDate = date
		}
		if valleyCount == 0 || sessionCount < valleyCount {
			valleyCount = sessionCount
			valleyDate = date
		}
	}
	sortDatesAndCounts(dates, counts)
	trend := DailyTrendData{Dates: dates, Counts: counts}
	sums := make(map[string]dailyCacheSums, len(cache.DailyRuntime))
	for date, runtime := range cache.DailyRuntime {
		value := dailyCacheSums{}
		for _, stat := range runtime.CostModelStats {
			value.read += stat.CacheReadTokens
			value.write += stat.CacheCreationTokens
			value.input += stat.CacheInputTokens
		}
		sums[date] = value
	}
	applyDailyCache(&trend, sums)
	return trend, &SessionStats{
		TotalSessions:   cache.TotalSessions,
		PeakDate:        peakDate,
		PeakCount:       peakCount,
		ValleyDate:      valleyDate,
		ValleyCount:     valleyCount,
		DailySessionMap: dailySessionMap,
	}
}

func hourlyAndWorkHoursFromCache(cache *CacheFile) (map[string]int, *WorkHoursStats) {
	hourlyCountsMap := make(map[string]int, 24)
	hourlyData := make([]HourlyItem, 0, 24)
	workHoursCount := 0
	offHoursCount := 0
	peakHour := -1
	peakHourCount := 0
	for hour := 0; hour < 24; hour++ {
		count := cache.HourlyStats[hour].MessageCount

		isWorkHour := hour >= 9 && hour <= 18
		hourlyData = append(hourlyData, HourlyItem{
			Hour:       hour,
			HourLabel:  fmt.Sprintf("%02d:00", hour),
			Count:      count,
			IsWorkHour: isWorkHour,
		})
		if isWorkHour {
			workHoursCount += count
		} else {
			offHoursCount += count
		}
		hourlyCountsMap[fmt.Sprintf("%02d", hour)] = count
		if count > peakHourCount {
			peakHourCount = count
			peakHour = hour
		}
	}

	totalCount := workHoursCount + offHoursCount
	workRatio := 0.0
	if totalCount > 0 {
		workRatio = float64(workHoursCount) / float64(totalCount) * 100
	}
	return hourlyCountsMap, &WorkHoursStats{
		HourlyData:     hourlyData,
		WorkHoursCount: workHoursCount,
		OffHoursCount:  offHoursCount,
		WorkHoursRatio: workRatio,
		PeakHour:       peakHour,
		PeakHourCount:  peakHourCount,
	}
}

func dailyTrendFromActivity(activity []DailyActivity, runtime map[string]*ProjectAggregate) DailyTrendData {
	dates := make([]string, 0, len(activity))
	counts := make([]int, 0, len(activity))
	for _, day := range activity {
		dates = append(dates, day.Date)
		counts = append(counts, day.MessageCount)
	}
	sortDatesAndCounts(dates, counts)
	trend := DailyTrendData{Dates: dates, Counts: counts}
	sums := make(map[string]dailyCacheSums, len(runtime))
	for date, agg := range runtime {
		if agg == nil {
			continue
		}
		value := dailyCacheSums{}
		for _, stat := range agg.CostModelStats {
			value.read += stat.CacheReadTokens
			value.write += stat.CacheCreationTokens
			value.input += stat.CacheInputTokens
		}
		sums[date] = value
	}
	applyDailyCache(&trend, sums)
	return trend
}

func hourlyCountsFromItems(items []HourlyItem) map[string]int {
	hourlyCounts := make(map[string]int, len(items))
	for _, item := range items {
		hourlyCounts[fmt.Sprintf("%02d", item.Hour)] = item.Count
	}
	return hourlyCounts
}

func buildProjectStatsData(projects []ProjectStatItem, totalMessages int, sessionStats *SessionStats, sessionAnalysis *SessionAnalysisData) *ProjectStatsData {
	projectStatsData := &ProjectStatsData{
		Projects:      projects,
		TotalMessages: totalMessages,
	}
	for _, proj := range projects {
		if totalMessages == 0 {
			projectStatsData.TotalMessages += proj.MessageCount
		}
		projectStatsData.TotalSessions += proj.SessionCount
	}
	if sessionStats != nil {
		projectStatsData.TotalSessions = sessionStats.TotalSessions
	}
	if sessionAnalysis != nil {
		projectStatsData.TotalSessions = len(sessionAnalysis.Sessions)
		if sessionStats != nil {
			sessionStats.TotalSessions = projectStatsData.TotalSessions
		}
	}
	return projectStatsData
}

func buildToolAnalysisFromCache(cache *CacheFile) *ToolAnalysisData {
	if cache.ToolAnalysis == nil {
		return nil
	}
	analysisCopy := *cache.ToolAnalysis
	analysisCopy.Tools = append([]ToolStatItem(nil), cache.ToolAnalysis.Tools...)
	analysisCopy.ByModel = append([]ToolModelStatItem(nil), cache.ToolAnalysis.ByModel...)
	return &analysisCopy
}

// sortDatesAndCounts 按日期排序日期和计数数组
func sortDatesAndCounts(dates []string, counts []int) {
	items := make([]struct {
		date  string
		count int
	}, 0, len(dates))
	for i, date := range dates {
		count := 0
		if i < len(counts) {
			count = counts[i]
		}
		items = append(items, struct {
			date  string
			count int
		}{date: date, count: count})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].date < items[j].date
	})
	for i, item := range items {
		dates[i] = item.date
		counts[i] = item.count
	}
}

// sortProjectStats 按消息数排序项目统计
func sortProjectStats(projects []ProjectStatItem) {
	sort.SliceStable(projects, func(i, j int) bool {
		if projects[i].MessageCount != projects[j].MessageCount {
			return projects[i].MessageCount > projects[j].MessageCount
		}
		return projects[i].Project < projects[j].Project
	})
}

func sortModelUsage(models []ModelUsageItem) {
	sort.SliceStable(models, func(i, j int) bool {
		if models[i].Count != models[j].Count {
			return models[i].Count > models[j].Count
		}
		return models[i].Model < models[j].Model
	})
}

func modelUsageItemsFromCache(cached *CacheFile) []ModelUsageItem {
	if cached == nil {
		return nil
	}
	modelUsage := make([]ModelUsageItem, 0, len(cached.ModelUsage))
	for _, mu := range cached.ModelUsage {
		modelUsage = append(modelUsage, *mu)
	}
	sortModelUsage(modelUsage)
	return modelUsage
}

func sortRuntimeToolSignals(tools []RuntimeToolSignal) {
	sort.SliceStable(tools, func(i, j int) bool {
		if tools[i].Count != tools[j].Count {
			return tools[i].Count > tools[j].Count
		}
		return tools[i].Server+"::"+tools[i].Tool < tools[j].Server+"::"+tools[j].Tool
	})
}

func sortToolStats(tools []ToolStatItem) {
	sort.SliceStable(tools, func(i, j int) bool {
		if tools[i].CallCount != tools[j].CallCount {
			return tools[i].CallCount > tools[j].CallCount
		}
		return tools[i].Tool < tools[j].Tool
	})
}

func maybeValidateDashboardData(source string, data *DashboardData) {
	if !dashboardValidationEnabled() {
		return
	}
	report := buildDashboardConsistencyReport(data)
	if len(report.Issues) > 0 {
		Warn("Dashboard 数据一致性检查发现问题",
			"source", source,
			"issues", strings.Join(report.Issues, "; "),
		)
		return
	}
	Debug("Dashboard 数据一致性检查通过", "source", source)
}

func dashboardValidationEnabled() bool {
	value := strings.TrimSpace(os.Getenv("CC_INSIGHTS_VALIDATE"))
	return value == "1" || strings.EqualFold(value, "true") || strings.EqualFold(value, "yes")
}

func buildDashboardData(tf TimeFilter, preset string) (*DashboardData, string, error) {
	data, err := buildDataFromParsing(tf, preset)
	if err != nil {
		return nil, "parsing", err
	}
	return data, "parsing", nil
}

func buildDashboardDataWithCache(cache *CacheFile, tf TimeFilter, preset string) (*DashboardData, string, error) {
	data, err := buildDataFromCache(cache, tf, preset)
	if err == nil {
		return data, "cache", nil
	}
	return nil, "cache", err
}

func dashboardRuntimeCache(data *DashboardData) *CacheFile {
	if data != nil && data.RuntimeCache != nil {
		return data.RuntimeCache
	}
	return nil
}

type dashboardDataLoader func(TimeFilter, string) (*DashboardData, string, error)

func loadDashboardDataWithFilter(filter AnalysisFilter, load dashboardDataLoader) (*DashboardData, string, error) {
	if filter.ProviderSet && filter.Provider != "" {
		config := configForAnalysisFilter(cfg, filter)
		cache, err := providerCacheForConfig(config, false)
		if err != nil {
			return nil, "cache", err
		}
		if filter.Session != "" || filter.Project != "" {
			cache, err = cache.materialize(blockQuery{window: rangeForBlocks(filter.TimeFilter), project: filter.Project, session: filter.Session})
			if err != nil {
				return nil, "cache", err
			}
		}
		data, source, err := buildDashboardDataWithCache(cache, filter.TimeFilter, filter.Preset)
		if err != nil {
			return nil, source, err
		}
		applyDashboardFilter(data, filter)
		return data, source, nil
	}
	data, source, err := load(filter.TimeFilter, filter.Preset)
	if err != nil {
		return nil, source, err
	}
	applyDashboardFilter(data, filter)
	return data, source, nil
}

func providerCacheForConfig(config Config, force bool) (*CacheFile, error) {
	provider := resolveProvider(config.Provider, config.DataDir)
	config.Provider = provider
	key := providerCachePoolKey(config)
	providerCachePool.RLock()
	cached := providerCachePool.items[key]
	providerCachePool.RUnlock()
	if ok, err := reusableProviderCache(cached, provider, force); ok || err != nil {
		return cached, err
	}

	providerCachePool.Lock()
	cached = providerCachePool.items[key]
	if ok, err := reusableProviderCache(cached, provider, force); ok || err != nil {
		providerCachePool.Unlock()
		return cached, err
	}
	// 磁盘缓存结构仍可用时，先把旧缓存交给请求，再后台强制刷新；
	// 避免活跃大会话重建阻塞首次 API 响应。
	if !force && cached == nil {
		if stale, ok := loadStaleProviderCache(config, provider); ok {
			providerCachePool.items[key] = stale
			startRefresh := !providerCachePool.refreshing[key] && providerCachePool.loading[key] == nil
			if startRefresh {
				providerCachePool.refreshing[key] = true
			}
			providerCachePool.Unlock()
			if startRefresh {
				go refreshProviderCacheAsync(key, config)
			}
			return stale, nil
		}
	}
	loading := providerCachePool.loading[key]
	if loading != nil {
		providerCachePool.Unlock()
		<-loading.done
		return loading.cache, loading.err
	}
	loading = &providerCacheLoad{done: make(chan struct{})}
	providerCachePool.loading[key] = loading
	providerCachePool.Unlock()

	cache, err := refreshCacheForConfig(config, force)
	providerCachePool.Lock()
	if err == nil {
		providerCachePool.items[key] = cache
	}
	loading.cache = cache
	loading.err = err
	delete(providerCachePool.loading, key)
	close(loading.done)
	providerCachePool.Unlock()
	return cache, err
}

// loadStaleProviderCache 加载结构仍匹配的磁盘缓存；不检查数据新鲜度，
// 供 provider cache 后台刷新前的 stale-while-revalidate 使用。
func loadStaleProviderCache(config Config, provider Provider) (*CacheFile, bool) {
	cache, err := loadCacheHeader(cachePathForConfig(config))
	if err != nil {
		return nil, false
	}
	if !cache.currentCalendar() ||
		cache.Provider != string(provider) ||
		(cache.DataDir != "" && !sameDataDir(cache.DataDir, config.DataDir)) {
		return nil, false
	}
	rulesHash, err := currentBashRulesHash()
	if err != nil || cache.BashRulesHash != rulesHash {
		return nil, false
	}
	return cache, true
}

func refreshProviderCacheAsync(key string, config Config) {
	cache, err := refreshCacheForConfig(config, true)
	providerCachePool.Lock()
	if err != nil {
		Warn("provider cache 后台刷新失败", "provider", string(config.Provider), "error", err.Error())
	} else if cache != nil {
		providerCachePool.items[key] = cache
	}
	delete(providerCachePool.refreshing, key)
	providerCachePool.Unlock()
}

// prewarmProviderCaches 后台预热跨渠道对比会使用的全部 provider cache。
func prewarmProviderCaches(config Config) {
	go func() {
		if _, err := loadCommandCompareSources(config, func(sub Config) (*CacheFile, error) {
			return providerCacheForConfig(sub, false)
		}); err != nil {
			Warn("provider cache 预热失败", "error", err.Error())
		}
	}()
}

func reusableProviderCache(cache *CacheFile, provider Provider, force bool) (bool, error) {
	if cache == nil || force || cache.Provider != string(provider) {
		return false, nil
	}
	rulesHash, err := currentBashRulesHash()
	if err != nil {
		return false, err
	}
	return cache.currentCalendar() && cache.BashRulesHash == rulesHash, nil
}

func providerCachePoolKey(config Config) string {
	config.Provider = resolveProvider(config.Provider, config.DataDir)
	return cachePathForConfig(config) + "\x00" + config.DataDir
}

// sendJSON 发送 JSON 响应
func sendJSON(w http.ResponseWriter, v interface{}) error {
	return json.NewEncoder(w).Encode(v)
}

// sendError 发送错误响应
func sendError(w http.ResponseWriter, message string) {
	w.WriteHeader(http.StatusBadRequest)
	sendJSON(w, APIResponse{
		Success: false,
		Error:   message,
	})
}

// === P0: 优雅降级 - Safe Parse 容错包装函数 ===

// emptyProjectAggregate 返回安全的空 ProjectAggregate
func emptyProjectAggregate() *ProjectAggregate {
	agg := newProjectAggregate()
	agg.finalize()
	return agg
}

// safeParseHistoryConcurrent 安全解析 history（容错包装）
func safeParseHistoryConcurrent(tf TimeFilter) ([]CommandStats, map[string]int, error) {
	cmdStats, hourlyCounts, err := ParseHistoryConcurrent(tf)
	if err != nil {
		// history.jsonl 是 claude 专属的可选文件：codex/zcode 等渠道没有该文件属正常情况。
		if !os.IsNotExist(err) {
			Warn("ParseHistoryConcurrent 失败，使用空结果", "error", err.Error())
		}
		return []CommandStats{}, make(map[string]int), nil
	}
	return cmdStats, hourlyCounts, nil
}

// safeParseProjectsOnce 安全解析项目数据（容错包装）
func safeParseProjectsOnce(tf TimeFilter) (*ProjectAggregate, error) {
	agg, err := ParseProjectsConcurrentOnce(tf)
	if err != nil {
		Warn("ParseProjectsConcurrentOnce 失败，使用空结果", "error", err.Error())
		return emptyProjectAggregate(), nil
	}
	return agg, nil
}

// safeParseDebugLogs 安全解析 debug 日志（容错包装）
func safeParseDebugLogs(tf TimeFilter) ([]RuntimeToolSignal, error) {
	tools, err := ParseDebugLogsConcurrent(tf)
	if err != nil {
		Warn("ParseDebugLogsConcurrent 失败，使用空结果", "error", err.Error())
		return []RuntimeToolSignal{}, nil
	}
	return tools, nil
}

// safeParseSessionStats 安全解析会话统计（容错包装）
func safeParseSessionStats(tf TimeFilter) (*SessionStats, error) {
	stats, err := ParseSessionStatsWithFilter(tf)
	if err != nil {
		Warn("ParseSessionStatsWithFilter 失败，使用空结果", "error", err.Error())
		return &SessionStats{
			TotalSessions:   0,
			DailySessionMap: make(map[string]int),
		}, nil
	}
	return stats, nil
}

// safeParseTasksOnce 安全解析 tasks/ 目录（容错包装，M4）
func safeParseTasksOnce(tf TimeFilter) (*TaskAnalysisData, error) {
	data, err := ParseTasksConcurrent(tf)
	if err != nil {
		Warn("ParseTasksConcurrent 失败，使用空结果", "error", err.Error())
		return &TaskAnalysisData{}, nil
	}
	return data, nil
}

// extractSessionStatsFromAggregate 从已解析的 ProjectAggregate 中提取会话统计
// P0 优化: 直接从内存中的 aggregate 提取，不重新读取文件
func extractSessionStatsFromAggregate(agg *ProjectAggregate) (*SessionStats, error) {
	if agg == nil || agg.DailySessions == nil {
		return &SessionStats{
			TotalSessions:   0,
			DailySessionMap: make(map[string]int),
		}, nil
	}

	dailyMap := make(map[string]int)
	uniqueSessions := make(map[string]bool)
	peakDate, peakCount := "", 0
	valleyDate, valleyCount := "", 0

	for date, sessions := range agg.DailySessions {
		count := len(sessions)
		dailyMap[date] = count
		for sessionID := range sessions {
			uniqueSessions[sessionID] = true
		}
		if count > peakCount {
			peakCount = count
			peakDate = date
		}
		if valleyCount == 0 || count < valleyCount {
			valleyCount = count
			valleyDate = date
		}
	}

	return &SessionStats{
		TotalSessions:   len(uniqueSessions),
		PeakDate:        peakDate,
		PeakCount:       peakCount,
		ValleyDate:      valleyDate,
		ValleyCount:     valleyCount,
		DailySessionMap: dailyMap,
	}, nil
}

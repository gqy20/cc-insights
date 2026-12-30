package main

import (
	"bufio"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// CacheVersion 缓存格式/分析语义版本：分类规则等分析语义变更时必须升级，
// 否则旧二进制构建的缓存会被新代码当作有效数据复用。
// 4.16 起缓存用 gob 序列化（旧 JSON 缓存解码失败会自动全量重建）。
// 4.18 起按天快照序列化 TaskAgg（todo/任务按天归因，时间过滤查询可重建）。
// 4.19 修 4.18 版本号撞车：pi usage 解析落地时未实际升版本（diff 未含 cache.go），
// 中间版本二进制构建的 4.18 缓存对 pi token 语义已过期，须强制重建。
// 4.20 opencode step-finish tokens 解析落地。
// 4.21 opencode 新版 sqlite 布局（opencode.db）接入：旧布局缓存为空数据的
// 机器需要重建才能读到 sqlite 数据。
// 4.22 qoder provider 接入：transcript 为 Claude 兼容 schema，但 token 恒为 0、
// 计费口径是 credits；auto 探测顺序调整后 ~/.qoder 不再被认成 claude。
// 4.23 用量记账按 message.id 去重：一次 API 响应会被拆成多条 assistant 记录，且 Claude
// 在每条上重复同一份 usage，旧缓存的请求数虚高约 2.3 倍、token/成本虚高约 2.0 倍。
// 同批引入 credits 与上下文峰值（Qoder）、compact_boundary 压缩代价（Claude+Qoder）。
// 4.24 qoder 估算输入 token：CostModelStats 新增 context_ratio_sum 累加，旧缓存没有
// 该字段（恒 0），不重建则估算输入不展示。
// 4.25 pi/opencode 的 cacheWrite 计入缓存写入与 CachedInputTokens。
// 4.26 zcode 的 cache.write 同样计入。
// 4.27 统一缓存占比分母（input 是否已含 cached 按 provider 区分），
// 并为 Claude 补齐 ContextStats / 命中率。
// 4.28 项目/会话/agent 成本统计补充缓存读写与占比。
// 4.29 Claude cache_creation 5m/1h 分档与差异化计价。
// 4.30 多 provider 新版格式补全；无 is_error 的工具输出文本命中降级为 suspect_* 疑似失败。
// 4.31 Codex 新版 event_msg/item_completed 结构化命令/MCP/文件结果接入。
// 4.32 命令失败信号补齐：pi/DSH pending 命令归因回写、zcode/opencode 非零退出码计入确认失败、DSH pwsh 归一为 Bash。
// 4.33 DSH tool/result 顶层 error.name/code 计入确认失败。
// 4.34 Codex .jsonl.zst 透明解压；缓存新增命令分层 CommandStrata。
// 4.35 命令链未归因计数、独立 rg 无匹配及 DSH 嵌套调用。
// 4.36 保留命令失败指纹与时间，支持跨日重复失败检测。
// 4.37 确认失败按性质分组，保留原始分类和原因。
// 4.38 SQLite 分块，沿用 4.37 文件级统计口径。
// 4.39 DSH 排除 seeded 子会话复制的父历史。
// 4.40 Codex 按会话累计用量过滤重复 token_count，续解析保留最近累计值。
// 4.41 各渠道分离常驻进程耗时，按 shell 结束语句判断搜索无匹配。
// 4.42 各渠道统一按本地自然日和小时聚合，保留仅有用量或工具的日期。
const CacheVersion = "4.42"

// Windows 的 time.Local 名称可能只是 Local，附加冬夏时区，避免切换设备时复用旧分桶。
func dailyZoneKey() string {
	jan := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	return "local-v1/" + time.Local.String() + "/" + jan.Format("MST-07:00") + "/" + jan.AddDate(0, 6, 0).Format("MST-07:00")
}

func (cf *CacheFile) currentCalendar() bool {
	return cf.Version == CacheVersion && cf.DayZone == dailyZoneKey()
}

// CacheFile 缓存文件结构
type CacheFile struct {
	DayZone       string
	fileIndex     map[string][2]int64
	sources       []*CacheFile
	storePath     string
	sessionKeys   map[string][]string
	Version       string           // 缓存格式版本
	Provider      string           `json:"provider,omitempty"`
	DataDir       string           `json:"data_dir,omitempty"` // 构建时的数据目录：换目录后缓存失效
	LastUpdate    time.Time        // 最后缓存时间戳
	TimeRange     TimeRange        // 缓存覆盖的时间范围
	BuildID       string           `json:"build_id,omitempty"`
	BashRulesHash string           `json:"bash_rules_hash,omitempty"`
	BuildStats    *CacheBuildStats `json:"build_stats,omitempty"`

	// 预聚合数据
	DailyStats map[string]*DayAggregate // "2026-01-08" -> 当天所有统计
	// HourlyStats/WeekdayStats 用值数组：gob 无法编码指针数组中的 nil 元素
	HourlyStats [24]HourAggregate // 每小时统计（零值=无数据）

	// 全局统计
	TotalMessages       int // 总消息数
	TotalSessions       int // 总会话数
	ProjectStats        map[string]*ProjectStatItem
	ModelUsage          map[string]*ModelUsageItem
	RuntimeToolSignals  map[string]int
	ToolStats           map[string]*ToolStatItem
	ToolAnalysis        *ToolAnalysisData
	SkillAnalysis       *SkillAnalysisData
	FailureAnalysis     *FailureAnalysisData
	SessionAnalysis     *SessionAnalysisData
	EventAnalysis       *EventAnalysisData
	AgentAnalysis       *AgentAnalysisData
	CommandAnalysis     *CommandAnalysisData
	CostAnalysis        *CostAnalysisData
	FileAnalysis        *FileAnalysisData
	TaskPlanAnalysis    *TaskPlanAnalysisData                      `json:"task_plan_analysis,omitempty"`
	ToolPerformance     *ToolPerformanceData                       `json:"tool_performance,omitempty"`
	WeekdayStats        [7]WeekdayItem                             // 零值=无数据（gob 不支持指针数组 nil 元素）
	ProjectFiles        map[string]*ProjectFileCache               `json:"project_file_caches,omitempty"`
	DailyRuntime        map[string]ProjectFileAggregate            `json:"daily_runtime,omitempty"`
	DailyProjectRuntime map[string]map[string]ProjectFileAggregate `json:"daily_project_runtime,omitempty"`
	DailySessionRuntime map[string]map[string]ProjectFileAggregate `json:"daily_session_runtime,omitempty"`
	// CommandStrata 缓存构建期预聚合的命令分层；查询期只做日期过滤与跨渠道归一。
	CommandStrata map[string][]CachedCommandStratum `json:"command_strata,omitempty"`
}

// CacheBuildStats 记录最近一次缓存构建的结构化元数据
type CacheBuildStats struct {
	BuildID         string `json:"build_id,omitempty"`
	BuiltAt         string `json:"built_at"`
	BuildDurationMs int64  `json:"build_duration_ms"`
	TotalFiles      int    `json:"total_files"`
	ReusedFiles     int    `json:"reused_files"`
	ParsedFiles     int    `json:"parsed_files"`
	BashRulesHash   string `json:"bash_rules_hash,omitempty"`
}

// ProjectFileCache 单个 projects JSONL 文件的增量缓存
type ProjectFileCache struct {
	Path        string               `json:"path"`
	Size        int64                `json:"size"`
	ModTimeUnix int64                `json:"mod_time_unix"`
	Aggregate   ProjectFileAggregate `json:"aggregate"`
	// ParsedOffset 上次解析消费到的字节偏移（codex append-only 文件 tail 增量用）
	ParsedOffset int64 `json:"parsed_offset,omitempty"`
	// TailState codex 续解析状态快照（claude 为 nil）
	TailState *SessionTailState `json:"tail_state,omitempty"`
}

// ProjectFileAggregate 可序列化的文件级聚合快照
type ProjectFileAggregate struct {
	FailureNatures          map[failureNatureKey]int                   `json:"-"`
	CommandFailures         []CommandFailureEvent                      `json:"-"`
	ProjectStats            map[string]ProjectStatItem                 `json:"project_stats,omitempty"`
	WeekdayData             [7]WeekdayItem                             `json:"weekday_data"`
	DailyActivity           map[string]int                             `json:"daily_activity,omitempty"`
	DailySessions           map[string][]string                        `json:"daily_sessions,omitempty"`
	DailyProjectCounts      map[string]map[string]int                  `json:"daily_project_counts,omitempty"`
	DailyModelCounts        map[string]map[string]int                  `json:"daily_model_counts,omitempty"`
	DailyModelTokens        map[string]map[string]int                  `json:"daily_model_tokens,omitempty"`
	DailyHourlyCounts       map[string][24]int                         `json:"daily_hourly_counts,omitempty"`
	DailyRuntime            map[string]ProjectFileAggregate            `json:"daily_runtime,omitempty"`
	DailyProjectRuntime     map[string]map[string]ProjectFileAggregate `json:"daily_project_runtime,omitempty"`
	DailySessionRuntime     map[string]map[string]ProjectFileAggregate `json:"daily_session_runtime,omitempty"`
	HourlyCounts            [24]int                                    `json:"hourly_counts"`
	ModelUsage              map[string]ModelUsageItem                  `json:"model_usage,omitempty"`
	CostModelStats          map[string]CostModelStat                   `json:"cost_model_stats,omitempty"`
	CostProjectStats        map[string]CostProjectStat                 `json:"cost_project_stats,omitempty"`
	CostSessionStats        map[string]CostSessionStat                 `json:"cost_session_stats,omitempty"`
	CostAgentStats          map[string]CostAgentStat                   `json:"cost_agent_stats,omitempty"`
	ContextStats            *ContextAnalysisData                       `json:"context_stats,omitempty"`
	BudgetTimeline          []BudgetTimelineItem                       `json:"budget_timeline,omitempty"`
	ToolStats               map[string]ToolStatItem                    `json:"tool_stats,omitempty"`
	ToolModelStats          map[string]ToolModelStatItem               `json:"tool_model_stats,omitempty"`
	FailureReasons          map[string]FailureReasonStat               `json:"failure_reasons,omitempty"`
	FailureToolReasons      map[string]FailureToolReasonStat           `json:"failure_tool_reasons,omitempty"`
	FailureModelReasons     map[string]FailureModelReasonStat          `json:"failure_model_reasons,omitempty"`
	FailureSamples          []ToolFailureSample                        `json:"failure_samples,omitempty"`
	SessionStats            map[string]SessionAnalysisItem             `json:"session_stats,omitempty"`
	SessionQueueOps         map[string]int                             `json:"session_queue_ops,omitempty"`
	EventTypes              map[string]int                             `json:"event_types,omitempty"`
	HookStats               map[string]HookStatItem                    `json:"hook_stats,omitempty"`
	SkillStats              map[string]SkillStatItem                   `json:"skill_stats,omitempty"`
	InstalledSkills         map[string]InstalledSkillItem              `json:"installed_skills,omitempty"`
	SkillUsageStats         map[string]SkillUsageStat                  `json:"skill_usage_stats,omitempty"`
	SkillListingStats       map[string]int                             `json:"skill_listing_stats,omitempty"`
	SkillProjectStats       map[string]SkillProjectStat                `json:"skill_project_stats,omitempty"`
	SkillModelStats         map[string]SkillModelStat                  `json:"skill_model_stats,omitempty"`
	SkillAgentStats         map[string]SkillAgentStat                  `json:"skill_agent_stats,omitempty"`
	SkillSessionToolStats   map[string]SkillSessionToolStat            `json:"skill_session_tool_stats,omitempty"`
	SkillListingEvents      int                                        `json:"skill_listing_events,omitempty"`
	SkillInitialListings    int                                        `json:"skill_initial_listings,omitempty"`
	DynamicSkillEvents      int                                        `json:"dynamic_skill_events,omitempty"`
	PermissionModes         map[string]int                             `json:"permission_modes,omitempty"`
	OpenedFiles             map[string]FileAccessStat                  `json:"opened_files,omitempty"`
	BudgetSummary           *BudgetSummary                             `json:"budget_summary,omitempty"`
	EventSamples            []EventSample                              `json:"event_samples,omitempty"`
	AgentStats              map[string]AgentStatItem                   `json:"agent_stats,omitempty"`
	AgentModelStats         map[string]AgentModelStat                  `json:"agent_model_stats,omitempty"`
	AgentSessions           map[string][]string                        `json:"agent_sessions,omitempty"`
	BashCommandStats        map[string]BashCommandStat                 `json:"bash_command_stats,omitempty"`
	BashCommandModelStats   map[string]BashCommandModelStat            `json:"bash_command_model_stats,omitempty"`
	FileOperationStats      map[string]FileOperationStat               `json:"file_operation_stats,omitempty"`
	FileOperationModelStats map[string]FileOperationModelStat          `json:"file_operation_model_stats,omitempty"`
	FileHotStats            map[string]FileHotStat                     `json:"file_hot_stats,omitempty"`
	FileEditFailures        map[string]FileEditFailureAgg              `json:"file_edit_failures,omitempty"`
	FileSnapshotStats       map[string]FileSnapshotAgg                 `json:"file_snapshot_stats,omitempty"`
	FileEditedStats         map[string]FileEditedAgg                   `json:"file_edited_stats,omitempty"`
	FileDiffStats           map[string]FileDiffAgg                     `json:"file_diff_stats,omitempty"`
	PlanModeAgg             *SerializedPlanModeAgg                     `json:"plan_mode_agg,omitempty"`
	PlanStepAgg             *PlanStepAgg                               `json:"plan_step_agg,omitempty"`
	TaskAgg                 *TaskAgg                                   `json:"task_agg,omitempty"`
	GoalStatusAgg           *GoalStatusAgg                             `json:"goal_status_agg,omitempty"`
	ReminderAgg             *ReminderAgg                               `json:"reminder_agg,omitempty"`
	ToolPerfStats           map[string]ToolPerfAgg                     `json:"tool_perf_stats,omitempty"`
	SlowestCalls            []ToolSlowCallItem                         `json:"slowest_calls,omitempty"`
	TurnCount               int64                                      `json:"turn_count,omitempty"`
	TurnTotalDurationMs     int64                                      `json:"turn_total_duration_ms,omitempty"`
	TurnMaxDurationMs       int64                                      `json:"turn_max_duration_ms,omitempty"`
	SlowTurns               []TurnSlowItem                             `json:"slow_turns,omitempty"`
}

// DayAggregate 每日聚合数据
type DayAggregate struct {
	Date          string         // "2026-01-08"
	MessageCount  int            // 当天消息数
	SessionCount  int            // 当天会话数
	ToolCallCount int            // 当天工具调用数
	HourlyCounts  [24]int        // 每小时消息数
	ProjectCounts map[string]int // 项目 -> 消息数
	ModelCounts   map[string]int // 模型 -> 请求次数
	ModelTokens   map[string]int // 模型 -> token 数
}

// HourAggregate 每小时聚合数据
type HourAggregate struct {
	Hour         int // 0-23
	MessageCount int // 该小时消息数
	SessionCount int // 该小时会话数
}

// TimeRange 时间范围
type TimeRange struct {
	Start time.Time
	End   time.Time
}

// Contains 检查时间是否在范围内
func (tr TimeRange) Contains(t time.Time) bool {
	// 无限制情况
	if tr.Start.IsZero() && tr.End.IsZero() {
		return true
	}

	// 检查开始时间
	if !tr.Start.IsZero() && t.Before(tr.Start) {
		return false
	}

	// 检查结束时间
	if !tr.End.IsZero() && t.After(tr.End) {
		return false
	}

	return true
}

// Save 保存缓存到文件（gob 序列化：机器读写，无需跨语言可读性）
func (cf *CacheFile) Save(path string) error {
	// 确保目录存在
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf(tr("创建缓存目录失败: %w"), err)
	}

	tmpPath := path + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf(tr("写入缓存临时文件失败: %w"), err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	if err := gob.NewEncoder(w).Encode(cf); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf(tr("序列化缓存失败: %w"), err)
	}
	if err := w.Flush(); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf(tr("写入缓存临时文件失败: %w"), err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf(tr("写入缓存临时文件失败: %w"), err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf(tr("替换缓存文件失败: %w"), err)
	}

	return nil
}

// SaveDiagnostics 保存诊断命令需要的轻量缓存，避免 CLI rec 读取完整文件级缓存。
func (cf *CacheFile) SaveDiagnostics(path string) error {
	copyValue := *cf
	copyValue.ProjectFiles = nil
	return copyValue.Save(path)
}

// LoadCacheFile 从文件加载缓存
func LoadCacheFile(path string) (*CacheFile, error) {
	if indexedCache(path) {
		return loadBlocks(path, blockQuery{all: true, files: true})
	}
	// 检查文件是否存在
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, fmt.Errorf(tr("缓存文件不存在: %s"), path)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf(tr("读取缓存文件失败: %w"), err)
	}
	defer f.Close()

	var cache CacheFile
	if err := gob.NewDecoder(bufio.NewReaderSize(f, 1<<20)).Decode(&cache); err != nil {
		return nil, fmt.Errorf(tr("解析缓存文件失败: %w"), err)
	}

	return &cache, nil
}

// IsExpired 检查缓存是否过期
func (cf *CacheFile) IsExpired(dataLastModified time.Time) bool {
	// 如果数据文件的修改时间晚于缓存更新时间，则缓存过期
	return dataLastModified.After(cf.LastUpdate)
}

// QueryByTimeRange 按时间范围查询缓存数据
func (cf *CacheFile) QueryByTimeRange(start, end time.Time) *CacheFile {
	result := &CacheFile{
		Version:    cf.Version,
		DayZone:    cf.DayZone,
		Provider:   cf.Provider,
		LastUpdate: cf.LastUpdate,
		BuildID:    cf.BuildID,
		TimeRange: TimeRange{
			Start: start,
			End:   end,
		},
		BashRulesHash:       cf.BashRulesHash,
		BuildStats:          cloneCacheBuildStats(cf.BuildStats),
		DailyStats:          make(map[string]*DayAggregate),
		HourlyStats:         [24]HourAggregate{},
		ProjectStats:        make(map[string]*ProjectStatItem),
		ModelUsage:          make(map[string]*ModelUsageItem),
		RuntimeToolSignals:  make(map[string]int),
		ToolStats:           make(map[string]*ToolStatItem),
		DailyRuntime:        make(map[string]ProjectFileAggregate),
		DailyProjectRuntime: make(map[string]map[string]ProjectFileAggregate),
		DailySessionRuntime: make(map[string]map[string]ProjectFileAggregate),
	}

	queryRange := TimeRange{Start: start, End: end}
	runtimeAggregate := newProjectAggregate()
	hasRuntimeAggregate := false
	uniqueSessionIDs := make(map[string]bool)
	fallbackDailySessionTotal := 0

	// 遍历每日统计，过滤时间范围
	for date, dayStats := range cf.DailyStats {
		dateParsed, err := parseDateOnly(date)
		if err != nil {
			continue
		}

		if queryRange.Contains(dateParsed) {
			dayCopy := *dayStats
			dayCopy.ProjectCounts = copyIntMap(dayStats.ProjectCounts)
			dayCopy.ModelCounts = copyIntMap(dayStats.ModelCounts)
			dayCopy.ModelTokens = copyIntMap(dayStats.ModelTokens)
			result.DailyStats[date] = &dayCopy

			result.TotalMessages += dayStats.MessageCount
			fallbackDailySessionTotal += dayStats.SessionCount

			for hour, count := range dayStats.HourlyCounts {
				if count == 0 {
					continue
				}
				if result.HourlyStats[hour].Hour == 0 && result.HourlyStats[hour].MessageCount == 0 {
					result.HourlyStats[hour].Hour = hour
				}
				result.HourlyStats[hour].MessageCount += count
			}
			weekday := (int(dateParsed.Weekday()) + 6) % 7
			if result.WeekdayStats[weekday].WeekdayName == "" {
				result.WeekdayStats[weekday] = WeekdayItem{
					Weekday:     weekday,
					WeekdayName: weekdayName(weekday),
				}
			}
			result.WeekdayStats[weekday].MessageCount += dayStats.MessageCount

			for project, count := range dayStats.ProjectCounts {
				if result.ProjectStats[project] == nil {
					result.ProjectStats[project] = &ProjectStatItem{Project: project}
				}
				result.ProjectStats[project].MessageCount += count
			}
			for model, count := range dayStats.ModelCounts {
				if result.ModelUsage[model] == nil {
					result.ModelUsage[model] = &ModelUsageItem{Model: model}
				}
				result.ModelUsage[model].Count += count
			}
			for model, tokens := range dayStats.ModelTokens {
				if result.ModelUsage[model] == nil {
					result.ModelUsage[model] = &ModelUsageItem{Model: model}
				}
				result.ModelUsage[model].Tokens += tokens
			}
			if runtimeSnapshot, ok := cf.DailyRuntime[date]; ok {
				result.DailyRuntime[date] = runtimeSnapshot
				restoreProjectFileAggregate(runtimeSnapshot, runtimeAggregate)
				hasRuntimeAggregate = true
			}
			if projects, ok := cf.DailyProjectRuntime[date]; ok {
				if result.DailyProjectRuntime[date] == nil {
					result.DailyProjectRuntime[date] = make(map[string]ProjectFileAggregate)
				}
				for project, runtimeSnapshot := range projects {
					result.DailyProjectRuntime[date][project] = runtimeSnapshot
				}
			}
			for _, id := range cf.sessionKeys[date] {
				uniqueSessionIDs[id] = true
			}
			if sessions, ok := cf.DailySessionRuntime[date]; ok {
				if result.DailySessionRuntime[date] == nil {
					result.DailySessionRuntime[date] = make(map[string]ProjectFileAggregate)
				}
				for sessionID, runtimeSnapshot := range sessions {
					uniqueSessionIDs[sessionID] = true
					result.DailySessionRuntime[date][sessionID] = runtimeSnapshot
				}
			}
		}
	}
	if len(uniqueSessionIDs) > 0 {
		result.TotalSessions = len(uniqueSessionIDs)
	} else {
		result.TotalSessions = fallbackDailySessionTotal
	}

	if hasRuntimeAggregate {
		runtimeAggregate.finalize()
		// runtime 聚合的模型用量优先（带 token 明细），并集补充仅按日计数
		// 出现的渠道模型（pi/opencode 无 runtime 计数），避免混合渠道丢模型。
		if runtimeModels := copyModelUsageMap(runtimeAggregate.ModelUsage); len(runtimeModels) > 0 {
			for model, mu := range result.ModelUsage {
				if _, ok := runtimeModels[model]; !ok {
					runtimeModels[model] = mu
				}
			}
			result.ModelUsage = runtimeModels
		}
		result.ToolAnalysis = runtimeAggregate.ToolAnalysis
		result.SkillAnalysis = cloneSkillAnalysis(runtimeAggregate.SkillAnalysis)
		mergeInstalledSkillAnalysis(result.SkillAnalysis, cf.SkillAnalysis)
		result.FailureAnalysis = runtimeAggregate.FailureAnalysis
		result.EventAnalysis = runtimeAggregate.EventAnalysis
		result.AgentAnalysis = runtimeAggregate.AgentAnalysis
		result.CommandAnalysis = runtimeAggregate.CommandAnalysis
		result.CostAnalysis = runtimeAggregate.CostAnalysis
		result.SessionAnalysis = runtimeAggregate.SessionAnalysis
		// 标题是时间不变量，按天快照不携带：从缓存存储的会话数据按 sessionID 回填。
		mergeStoredSessionTitles(result.SessionAnalysis, cf)
		result.FileAnalysis = runtimeAggregate.FileAnalysis
		result.TaskPlanAnalysis = runtimeAggregate.TaskPlanAnalysis
		result.ToolPerformance = runtimeAggregate.ToolPerformance
		for _, tool := range runtimeAggregate.ToolAnalysis.Tools {
			toolCopy := tool
			result.ToolStats[tool.Tool] = &toolCopy
			if server, name, ok := splitRuntimeMCPToolName(tool.Tool); ok {
				result.RuntimeToolSignals[server+"::"+name] = tool.CallCount
			}
		}
	}

	return result
}

func copyModelUsageMap(src map[string]*ModelUsageItem) map[string]*ModelUsageItem {
	if len(src) == 0 {
		return make(map[string]*ModelUsageItem)
	}
	dst := make(map[string]*ModelUsageItem, len(src))
	for model, stat := range src {
		if stat == nil {
			continue
		}
		copyValue := *stat
		dst[model] = &copyValue
	}
	return dst
}

func cloneCacheBuildStats(source *CacheBuildStats) *CacheBuildStats {
	if source == nil {
		return nil
	}
	copyValue := *source
	return &copyValue
}

func cloneSessionAnalysis(source *SessionAnalysisData) *SessionAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.Sessions = append([]SessionAnalysisItem(nil), source.Sessions...)
	copyValue.TopFailures = append([]SessionAnalysisItem(nil), source.TopFailures...)
	copyValue.LongRunning = append([]SessionAnalysisItem(nil), source.LongRunning...)
	copyValue.Outcomes = append([]SessionOutcomeStat(nil), source.Outcomes...)
	copyValue.QueueOperations = append([]QueueOperationStat(nil), source.QueueOperations...)
	copyValue.Titles = append([]SessionTitleStat(nil), source.Titles...)
	return &copyValue
}

type sessionTitleRef struct {
	Title  string
	Source string
}

// mergeStoredSessionTitles 把缓存存储的会话标题按 sessionID 回填到重建结果。
// 标题是时间不变量（不参与时间过滤），但解析器只把它记在顶层 SessionStatsMap，
// 按天快照不携带——没有这步回填，任何时间过滤查询的会话列表都没有标题。
func mergeStoredSessionTitles(target *SessionAnalysisData, cf *CacheFile) {
	if target == nil || len(target.Sessions) == 0 || cf == nil {
		return
	}
	titles := storedSessionTitles(cf)
	if len(titles) == 0 {
		return
	}
	for i := range target.Sessions {
		stat := &target.Sessions[i]
		if stat.TitleSource != "" {
			continue
		}
		if ref, ok := titles[stat.SessionID]; ok {
			stat.Title = ref.Title
			stat.TitleSource = ref.Source
		}
	}
}

// storedSessionTitles 汇集缓存中的会话标题索引：
// SessionAnalysis（Top-100）+ 各文件缓存的 SessionStats（完整覆盖）。
func storedSessionTitles(cf *CacheFile) map[string]sessionTitleRef {
	titles := make(map[string]sessionTitleRef)
	if cf.SessionAnalysis != nil {
		for _, s := range cf.SessionAnalysis.Sessions {
			if s.Title != "" {
				titles[s.SessionID] = sessionTitleRef{Title: s.Title, Source: s.TitleSource}
			}
		}
	}
	for _, file := range cf.ProjectFiles {
		if file == nil || file.Aggregate.SessionStats == nil {
			continue
		}
		for id, stat := range file.Aggregate.SessionStats {
			if stat.Title == "" {
				continue
			}
			if _, exists := titles[id]; !exists {
				titles[id] = sessionTitleRef{Title: stat.Title, Source: stat.TitleSource}
			}
		}
	}
	return titles
}

func cloneToolAnalysis(source *ToolAnalysisData) *ToolAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.Tools = append([]ToolStatItem(nil), source.Tools...)
	copyValue.ByModel = append([]ToolModelStatItem(nil), source.ByModel...)
	return &copyValue
}

func cloneToolPerformance(source *ToolPerformanceData) *ToolPerformanceData {
	if source == nil {
		return nil
	}
	copyVal := *source
	copyVal.ByCategory = append([]ToolPerfCategoryItem(nil), source.ByCategory...)
	copyVal.CategoryGroups = make(map[string][]ToolPerfCategoryItem, len(source.CategoryGroups))
	for k, v := range source.CategoryGroups {
		copyVal.CategoryGroups[k] = append([]ToolPerfCategoryItem(nil), v...)
	}
	copyVal.SlowestCalls = append([]ToolSlowCallItem(nil), source.SlowestCalls...)
	copyVal.QualityDistribution = append([]QualityBucketItem(nil), source.QualityDistribution...)
	copyVal.SlowTurns = append([]TurnSlowItem(nil), source.SlowTurns...)
	return &copyVal
}

func cloneFailureAnalysis(source *FailureAnalysisData) *FailureAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.ByReason = append([]FailureReasonStat(nil), source.ByReason...)
	copyValue.ByToolReason = append([]FailureToolReasonStat(nil), source.ByToolReason...)
	copyValue.ByModelReason = append([]FailureModelReasonStat(nil), source.ByModelReason...)
	copyValue.ByNature = append([]nameCount(nil), source.ByNature...)
	copyValue.Samples = append([]ToolFailureSample(nil), source.Samples...)
	return &copyValue
}

func cloneCostAnalysis(source *CostAnalysisData) *CostAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.ByModel = append([]CostModelStat(nil), source.ByModel...)
	copyValue.ByProject = append([]CostProjectStat(nil), source.ByProject...)
	copyValue.BySession = append([]CostSessionStat(nil), source.BySession...)
	copyValue.ByAgent = append([]CostAgentStat(nil), source.ByAgent...)
	copyValue.BudgetTimeline = append([]BudgetTimelineItem(nil), source.BudgetTimeline...)
	if source.Context != nil {
		contextCopy := *source.Context
		copyValue.Context = &contextCopy
	}
	return &copyValue
}

func cloneEventAnalysis(source *EventAnalysisData) *EventAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.ByType = append([]EventTypeStat(nil), source.ByType...)
	copyValue.Hooks = append([]HookStatItem(nil), source.Hooks...)
	copyValue.Skills = append([]SkillStatItem(nil), source.Skills...)
	copyValue.PermissionModes = append([]PermissionModeStat(nil), source.PermissionModes...)
	copyValue.OpenedFiles = append([]FileAccessStat(nil), source.OpenedFiles...)
	copyValue.Samples = append([]EventSample(nil), source.Samples...)
	if source.Budget != nil {
		budgetCopy := *source.Budget
		copyValue.Budget = &budgetCopy
	}
	return &copyValue
}

func cloneSkillAnalysis(source *SkillAnalysisData) *SkillAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.Installed = append([]InstalledSkillItem(nil), source.Installed...)
	copyValue.Skills = append([]SkillUsageStat(nil), source.Skills...)
	copyValue.ListingSkills = append([]SkillListingStat(nil), source.ListingSkills...)
	copyValue.ByProject = append([]SkillProjectStat(nil), source.ByProject...)
	copyValue.ByModel = append([]SkillModelStat(nil), source.ByModel...)
	copyValue.ByAgent = append([]SkillAgentStat(nil), source.ByAgent...)
	copyValue.SessionAssociatedTools = append([]SkillSessionToolStat(nil), source.SessionAssociatedTools...)
	return &copyValue
}

func cloneAgentAnalysis(source *AgentAnalysisData) *AgentAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.Agents = append([]AgentStatItem(nil), source.Agents...)
	return &copyValue
}

func cloneCommandAnalysis(source *CommandAnalysisData) *CommandAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.BashCommands = append([]BashCommandStat(nil), source.BashCommands...)
	copyValue.BashFamilies = append([]BashCommandFamilyStat(nil), source.BashFamilies...)
	copyValue.RepeatedFailures = append([]RepeatedCommandFailure(nil), source.RepeatedFailures...)
	copyValue.RiskyCommands = append([]BashCommandStat(nil), source.RiskyCommands...)
	copyValue.FileOperations = append([]FileOperationStat(nil), source.FileOperations...)
	return &copyValue
}

func cloneFileAnalysis(source *FileAnalysisData) *FileAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.HotFiles = append([]FileHotItem(nil), source.HotFiles...)
	copyValue.EditFailures = append([]FileEditFailureItem(nil), source.EditFailures...)
	copyValue.Snapshots = append([]FileSnapshotItem(nil), source.Snapshots...)
	copyValue.EditedFiles = append([]FileEditedItem(nil), source.EditedFiles...)
	copyValue.ByModel = append([]FileOperationModelStat(nil), source.ByModel...)
	copyValue.DiffByExt = append([]FileDiffExtensionItem(nil), source.DiffByExt...)
	copyValue.DiffHotFiles = append([]FileDiffHotItem(nil), source.DiffHotFiles...)
	return &copyValue
}

func cloneTaskPlanAnalysis(source *TaskPlanAnalysisData) *TaskPlanAnalysisData {
	if source == nil {
		return nil
	}
	copyValue := *source
	copyValue.PlanFiles = append([]PlanFileItem(nil), source.PlanFiles...)
	copyValue.PlanSteps.ByStatus = append([]PlanStepStatusItem(nil), source.PlanSteps.ByStatus...)
	copyValue.PlanSteps.TopSteps = append([]PlanStepHotItem(nil), source.PlanSteps.TopSteps...)
	copyValue.GoalStatus = append([]GoalStatusItem(nil), source.GoalStatus...)
	if source.ReminderSummary.TopTaskSessions != nil {
		copyValue.ReminderSummary.TopTaskSessions = append([]ReminderSessionItem(nil), source.ReminderSummary.TopTaskSessions...)
	}
	if source.ReminderSummary.TopTodoSessions != nil {
		copyValue.ReminderSummary.TopTodoSessions = append([]ReminderSessionItem(nil), source.ReminderSummary.TopTodoSessions...)
	}
	copyValue.Tasks.StatusDistribution = append([]TaskStatusItem(nil), source.Tasks.StatusDistribution...)
	copyValue.Tasks.SessionTaskCounts = append([]SessionTaskItem(nil), source.Tasks.SessionTaskCounts...)
	return &copyValue
}

func weekdayName(weekday int) string {
	names := []string{tr("周一"), tr("周二"), tr("周三"), tr("周四"), tr("周五"), tr("周六"), tr("周日")}
	if weekday < 0 || weekday >= len(names) {
		return ""
	}
	return names[weekday]
}

// AddMessage 添加一条消息记录到每日聚合
func (da *DayAggregate) AddMessage(project string, hour int) {
	da.MessageCount++

	// 更新小时统计
	if hour >= 0 && hour < 24 {
		da.HourlyCounts[hour]++
	}

	// 更新项目统计
	if da.ProjectCounts == nil {
		da.ProjectCounts = make(map[string]int)
	}
	da.ProjectCounts[project]++
}

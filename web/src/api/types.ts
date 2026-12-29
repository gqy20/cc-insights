// API 响应类型（对应 cmd/insights 的 Go 结构）。
// Phase 1 先覆盖 overview 与 daily_trend；其余子结构 Phase 2+ 按需补全。

export interface TimeRange {
  preset: string
  start?: string
  end?: string
}

export interface ApiMeta {
  source?: string
  cache_version?: string
  generated_at?: string
  runtime_ms?: number
  time_range?: TimeRange
  filters?: Record<string, unknown>
}

// 交互式 API（/api/overview、/api/diagnostics、/api/detail/*）统一外层
export interface InteractiveResponse<T> {
  success: boolean
  meta?: ApiMeta
  data?: T
  error?: string
}

// /api/data 外层（APIResponse）
export interface ApiResponse<T> {
  success: boolean
  data?: T
  error?: string
}

// /api/overview
export interface OverviewSummary {
  messages: number
  sessions: number
  commands: number
  tool_calls: number
  failures: number
  failure_rate: number
  tokens: number
  projects: number
  model_count: number
  slowest_call_ms?: number
}

export interface OverviewTrend {
  dates: string[]
  messages: number[]
  sessions: number[]
  tokens: number[]
  failures: number[]
}

export interface OverviewData {
  summary: OverviewSummary
  trend: OverviewTrend
  top: Record<string, unknown>
  diagnostics: { total: number; top?: unknown[] }
}

// /api/data
export interface DailyTrend {
  dates: string[]
  counts: number[]
  cache_read?: number[]
  cache_write?: number[]
  cache_read_ratio?: number[]
}

// /api/version —— 构建版本（由 Go -ldflags -X main.version 注入）
export interface VersionInfo {
  version?: string
  commit?: string
  buildDate?: string
}

export interface CommandStat {
  command: string
  count: number
}
export interface ProjectStatItem {
  project: string
  session_count: number
  message_count: number
}
export interface ProjectStatsData {
  projects: ProjectStatItem[]
  [key: string]: unknown
}
export interface ModelUsageItem {
  model: string
  // Qoder 的内部别名对应的真实模型名；其他 provider 不下发。
  model_name?: string
  count: number
  tokens: number
  input_tokens?: number
  cached_input_tokens?: number
  output_tokens?: number
  reasoning_output_tokens?: number
}
export interface WeekdayItem {
  weekday: number
  weekday_name: string
  message_count: number
}
export interface WeekdayStats {
  weekday_data: WeekdayItem[]
  [key: string]: unknown
}
export interface WorkHourItem {
  hour: number
  hour_label: string
  count: number
  is_work_hour: boolean
}
export interface WorkHoursStats {
  hourly_data: WorkHourItem[]
  [key: string]: unknown
}

// quality 组子结构
export interface ToolCallStat {
  tool?: string
  model?: string
  call_count: number
  success_count: number
  failure_count: number
  missing_result_count?: number
  failure_rate?: number
}
export interface ToolAnalysisData {
  total_calls?: number
  total_failures?: number
  missing_results?: number
  tools?: ToolCallStat[]
  by_model?: ToolCallStat[]
  [key: string]: unknown
}
export interface FailureReasonStat {
  category: string
  reason: string
  count: number
}
export interface FailureAnalysisData {
  by_nature?: { name: string; count: number }[]
  total_failures?: number
  by_reason?: FailureReasonStat[]
  [key: string]: unknown
}
export interface CommandFamilyStat {
  family?: string
  command_name?: string
  call_count: number
  success_count: number
  failure_count: number
  failure_rate?: number
}
export interface CommandAnalysisData {
  bash_commands?: CommandFamilyStat[]
  bash_families?: CommandFamilyStat[]
  risky_commands?: CommandFamilyStat[]
  [key: string]: unknown
}
export interface FileAnalysisData {
  totals?: {
    unique_files?: number
    total_reads?: number
    total_edits?: number
    total_writes?: number
  }
  hot_files?: {
    path: string
    read_count: number
    edit_count: number
    write_count?: number
  }[]
  [key: string]: unknown
}
export interface ToolPerfCategoryItem {
  resident_count?: number
  category: string
  base_tool?: string
  call_count: number
  success_count: number
  error_count: number
  missing_count?: number
  avg_duration_ms?: number
  error_rate?: number
}
export interface ToolPerformanceData {
  resident_count?: number
  resident_duration_ms?: number
  total_paired_calls?: number
  total_errors?: number
  overall_error_rate?: number
  overall_avg_duration_ms?: number
  by_category?: ToolPerfCategoryItem[]
  [key: string]: unknown
}

// cost + runtime 组子结构（Phase 3c）
export interface CostByModel {
  model: string
  // Qoder 的内部别名对应的真实模型名；其他 provider 不下发。
  model_name?: string
  request_count: number
  total_tokens?: number
  // Qoder 的估算输入 token（按 context_usage_ratio×模型窗口推算，仅输入侧，~ 口径）。
  est_input_tokens?: number
  input_tokens?: number
  output_tokens?: number
  cache_read_input_tokens?: number
  cache_creation_input_tokens?: number
  cache_creation_1h_input_tokens?: number
  cache_read_ratio?: number
  input_cost_cny?: number
  output_cost_cny?: number
  cache_read_cost_cny?: number
  cache_creation_cost_cny?: number
  cost_cny?: number
  input_cost_usd?: number
  output_cost_usd?: number
  cache_read_cost_usd?: number
  cache_creation_cost_usd?: number
  cost_usd?: number
}
export interface CostByProject {
  project: string
  total_tokens?: number
  cache_read_input_tokens?: number
  cache_creation_input_tokens?: number
  cache_read_ratio?: number
}
export interface CostBySession {
  session_id: string
  project?: string
  model?: string
  total_tokens?: number
  cache_read_input_tokens?: number
  cache_creation_input_tokens?: number
  cache_read_ratio?: number
}
export interface ContextAnalysisData {
  token_events?: number
  context_compactions?: number
  max_input_tokens?: number
  max_total_tokens?: number
  cache_hit_rate?: number
  reasoning_output_ratio?: number
  avg_input_tokens?: number
  avg_reasoning_tokens?: number
  total_input_tokens?: number
  total_cached_input_tokens?: number
  total_cache_creation_tokens?: number
  total_reasoning_tokens?: number
  [key: string]: unknown
}

export interface CostAnalysisData {
  currency?: string
  context?: ContextAnalysisData
  totals?: Record<string, number>
  by_model?: CostByModel[]
  by_project?: CostByProject[]
  by_session?: CostBySession[]
  [key: string]: unknown
}
export interface SessionStats {
  total_sessions?: number
  peak_date?: string
  peak_count?: number
  valley_date?: string
  valley_count?: number
  daily_session_map?: Record<string, number>
  [key: string]: unknown
}
export interface SessionOutcome {
  outcome: string
  count: number
}
export interface SessionAnalysisData {
  sessions?: unknown[]
  top_failures?: unknown[]
  long_running?: unknown[]
  outcomes?: SessionOutcome[]
  queue_operations?: unknown[]
  [key: string]: unknown
}
export interface AgentStat {
  agent_id: string
  is_sidechain?: boolean
  session_count?: number
  message_count?: number
  tool_call_count?: number
  tool_failure_count?: number
  [key: string]: unknown
}
export interface AgentAnalysisData {
  main_tool_calls?: number
  sidechain_tool_calls?: number
  agents?: AgentStat[]
  [key: string]: unknown
}
export interface PlanFileStat {
  file_path: string
  file_name: string
  char_count?: number
  [key: string]: unknown
}
export interface PlanStepStatusStat {
  status: string
  count?: number
  [key: string]: unknown
}
export interface PlanStepHotStat {
  step: string
  count?: number
  last_status?: string
  [key: string]: unknown
}
export interface PlanStepSummaryData {
  update_events?: number
  total_steps?: number
  max_steps_per_update?: number
  avg_steps_per_update?: number
  by_status?: PlanStepStatusStat[]
  top_steps?: PlanStepHotStat[]
  [key: string]: unknown
}
export interface TaskPlanAnalysisData {
  plan_lifecycle?: Record<string, number>
  plan_files?: PlanFileStat[]
  plan_steps?: PlanStepSummaryData
  [key: string]: unknown
}
export interface EventTypeStat {
  type: string
  count: number
}
export interface EventAnalysisData {
  total_events?: number
  by_type?: EventTypeStat[]
  hooks?: HookStat[]
  [key: string]: unknown
}

// 单个 hook 的执行状态统计：运行时间 + 成功/取消/失败分布
export interface HookStat {
  hook_name: string
  hook_event?: string
  success_count?: number
  cancelled_count?: number
  error_count?: number
  total_count?: number
  failure_rate?: number
  avg_duration_ms?: number
  session_count?: number
  sample_session?: string[]
  last_error?: string
  last_command?: string
}
export interface SkillStat {
  name: string
  invocation_count?: number
  tool_use_count?: number
  attachment_count?: number
  failure_count?: number
  installed?: boolean
  [key: string]: unknown
}
export interface SkillAnalysisData {
  total_installed?: number
  total_invocations?: number
  tool_use_invocations?: number
  attachment_invocations?: number
  failure_count?: number
  skills?: SkillStat[]
  installed?: SkillStat[]
  by_project?: unknown[]
  [key: string]: unknown
}
export interface RuntimeToolSignal {
  tool?: string
  count?: number
  [key: string]: unknown
}

export interface ProviderCapabilities {
  provider: string
  label: string
  confirmed_failure_signal: string
  failure_note?: string
  cache_read: boolean
  cache_write: boolean
  cache_note?: string
}

export interface DashboardData {
  timestamp?: string
  provider?: 'claude' | 'codex' | 'opencode' | 'pi' | 'zcode' | 'qoder' | 'dsh' | 'all' | string
  time_range?: TimeRange
  provider_capabilities?: ProviderCapabilities
  daily_trend: DailyTrend
  commands?: CommandStat[]
  project_stats?: ProjectStatsData
  model_usage?: ModelUsageItem[]
  weekday_stats?: WeekdayStats
  work_hours_stats?: WorkHoursStats
  tool_analysis?: ToolAnalysisData
  failure_analysis?: FailureAnalysisData
  command_analysis?: CommandAnalysisData
  file_analysis?: FileAnalysisData
  tool_performance?: ToolPerformanceData
  cost_analysis?: CostAnalysisData
  sessions?: SessionStats
  session_analysis?: SessionAnalysisData
  agent_analysis?: AgentAnalysisData
  task_plan_analysis?: TaskPlanAnalysisData
  event_analysis?: EventAnalysisData
  skill_analysis?: SkillAnalysisData
  runtime_tools?: RuntimeToolSignal[]
  [key: string]: unknown
}

// /api/timeline
export interface TimelineDay {
  date: string
  messages: number
  sessions: number
  tool_calls: number
  tokens: number
  failures: number
}

export interface TimelineData {
  start?: string
  end?: string
  days: TimelineDay[]
}

// 前端 filter（驱动所有 Query，见 hooks/useFilters.ts）
// /api/prompt-compare —— 跨渠道人类提示词数量
export interface PromptCompareChannel {
  provider: string
  count: number
}
export interface PromptCompareDay {
  date: string
  total: number
  counts: Record<string, number>
}
export interface PromptCompareReport {
  time_range: TimeRange
  filter: { project?: string }
  total: number
  latest_date?: string
  latest_count: number
  channels: PromptCompareChannel[]
  daily: PromptCompareDay[]
  insights: string[]
}

// /api/command-compare —— 跨渠道命令失败率分层
export interface CommandCompareFilter {
  project?: string
  model?: string
  family?: string
}
export interface CommandCompareStratum {
  provider: string
  project: string
  model: string
  family: string
  call_count: number
  success_count: number
  failure_count: number
  missing_result_count: number
  unattributed_count?: number
  failure_rate: number
  failure_rate_ci_low: number
  failure_rate_ci_high: number
  low_sample?: boolean
}
export interface CommandCompareReport {
  time_range: TimeRange
  providers: string[]
  skipped_providers?: string[]
  filter: CommandCompareFilter
  min_sample_calls: number
  total_strata: number
  strata: CommandCompareStratum[]
  provider_capabilities?: ProviderCapabilities[]
  insights: string[]
}

export interface Filters {
  preset: string
  provider?: 'claude' | 'codex' | 'opencode' | 'pi' | 'zcode' | 'qoder' | 'dsh' | 'all'
  start?: string
  end?: string
  project?: string
  tool?: string
  model?: string
  reason?: string
}

export const PRESETS = ['24h', '7d', '30d', '90d', 'all'] as const
export type Preset = (typeof PRESETS)[number]

// /api/diagnostics —— 诊断建议（对应 cli.go diagnosticFinding）
export interface DiagnosticEvidence {
  label: string
  value: string
}
export interface DiagnosticTrigger {
  metric: string
  value: string
  threshold: string
  source: string
  rationale?: string
}
export interface DiagnosticRootCause {
  type: string
  confidence: string
  summary: string
  evidence?: string[]
  recommendation_target: string
}
export interface DiagnosticExample {
  tool: string
  category?: string
  reason?: string
  project?: string
  session_id?: string
  timestamp?: string
  content_preview?: string
}
export interface DiagnosticAction {
  target: string
  action: string
  why: string
}
export interface DiagnosticFinding {
  id: string
  category: string
  severity: string
  title: string
  summary: string
  evidence: DiagnosticEvidence[]
  trigger?: DiagnosticTrigger
  root_causes?: DiagnosticRootCause[]
  targets?: string[]
  examples?: DiagnosticExample[]
  actions?: DiagnosticAction[]
  interpretation: string
  next_steps: string[]
  drilldown_commands?: unknown[]
  confidence: string
}
export interface NameCount {
  name: string
  count: number
}
export interface DiagnosticsReport {
  time_range?: TimeRange
  total_findings: number
  by_category: NameCount[]
  recommendations: DiagnosticFinding[]
  insights?: string[]
  detail?: unknown
}

// /api/detail/* —— 下钻（各 detail 结构不同，先宽松，Phase 4 下钻 UI 阶段细化）
export type DetailKind = 'failures' | 'commands' | 'tokens' | 'sessions' | 'tools'
export interface DetailReport {
  time_range?: TimeRange
  insights?: string[]
  [key: string]: unknown
}

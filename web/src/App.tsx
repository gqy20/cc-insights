import { BrowserPanel } from '@/components/dashboard/BrowserPanel'
import { useFilters } from '@/hooks/useFilters'
import { useView } from '@/hooks/useView'
import { useOverview, useDashboardData, useVersion } from '@/api/hooks'
import { PRESETS } from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { KpiCard } from '@/components/dashboard/KpiCard'
import { DailyTrendChart } from '@/components/charts/DailyTrendChart'
import { CommandsChart } from '@/components/charts/CommandsChart'
import { ProjectChart } from '@/components/charts/ProjectChart'
import { WeekdayChart } from '@/components/charts/WeekdayChart'
import { ModelChart } from '@/components/charts/ModelChart'
import { WorkHoursChart } from '@/components/charts/WorkHoursChart'
import { FailureReasonChart } from '@/components/charts/FailureReasonChart'
import { CommandFileChart } from '@/components/charts/CommandFileChart'
import { FileAnalysisChart } from '@/components/charts/FileAnalysisChart'
import { ToolModelFailureChart } from '@/components/charts/ToolModelFailureChart'
import { ToolPerformanceChart } from '@/components/charts/ToolPerformanceChart'
import { CostAnalysisChart } from '@/components/charts/CostAnalysisChart'
import { CacheDimensionChart } from '@/components/charts/CacheDimensionChart'
import { ContextStatsChart } from '@/components/charts/ContextStatsChart'
import { SessionChart } from '@/components/charts/SessionChart'
import { SessionAnalysisChart } from '@/components/charts/SessionAnalysisChart'
import { AgentChart } from '@/components/charts/AgentChart'
import { TaskPlanChart } from '@/components/charts/TaskPlanChart'
import { EventHookChart } from '@/components/charts/EventHookChart'
import { HookStatChart } from '@/components/charts/HookStatChart'
import { SkillAnalysisChart } from '@/components/charts/SkillAnalysisChart'
import { RuntimeToolsChart } from '@/components/charts/RuntimeToolsChart'
import { TopFilterBar } from '@/components/dashboard/TopFilterBar'
import { DiagnosticList } from '@/components/dashboard/DiagnosticList'
import { CommandComparePanel } from '@/components/dashboard/CommandComparePanel'
import { PromptComparePanel } from '@/components/dashboard/PromptComparePanel'
import { CompareFilterBar } from '@/components/dashboard/CompareFilterBar'
import { DrilldownPanel } from '@/components/dashboard/DrilldownPanel'
import { ThemeToggle } from '@/components/dashboard/ThemeToggle'

function App() {
  const [filters, setFilters] = useFilters()
  const [view, setView] = useView()
  const isOverview = view === 'overview'
  const overview = useOverview(filters, isOverview)
  const dashboard = useDashboardData(filters, isOverview)
  const version = useVersion().data?.version

  const s = overview.data?.summary
  const trend = overview.data?.trend
  const provider = dashboard.data?.provider
  const selectedProvider = provider ?? filters.provider ?? 'claude'
  const isInitialLoading =
    isOverview && ((overview.isLoading && !overview.data) || (dashboard.isLoading && !dashboard.data))
  const skillInvocations = dashboard.data?.skill_analysis?.total_invocations ?? 0
  const showSkillAnalysis = dashboard.isLoading || selectedProvider !== 'codex' || skillInvocations > 0
  const showAgentAnalysis = dashboard.isLoading || selectedProvider !== 'codex' || hasNonMainAgentData(dashboard.data?.agent_analysis)

  return (
    <div className="min-h-screen bg-background" data-provider={isOverview ? selectedProvider : 'all'}>
      <div className="w-full px-6 py-6 lg:px-10">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex min-w-0 flex-wrap items-center gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-2xl font-bold font-serif tracking-tight">cc-insights</h1>
              <Badge variant={selectedProvider === 'codex' ? 'default' : 'secondary'} className="font-mono">
                {isOverview ? providerLabel(selectedProvider) : view === 'browser' ? 'AI 浏览器' : '跨渠道对比'}
              </Badge>
              {version && (
                <span className="font-mono text-xs font-normal text-muted-foreground">
                  {version}
                </span>
              )}
            </div>
            <nav aria-label="页面导航" className="flex gap-1 rounded-lg bg-secondary p-1">
              <Button
                size="sm"
                variant={isOverview ? 'default' : 'ghost'}
                onClick={() => setView('overview')}
                className="px-3"
              >
                总览
              </Button>
              <Button
                size="sm"
                variant={view === 'compare' ? 'default' : 'ghost'}
                onClick={() => setView('compare')}
                className="px-3"
              >
                跨渠道对比
              </Button>
              <Button size="sm" variant={view === 'browser' ? 'default' : 'ghost'} onClick={() => setView('browser')}>
                AI 浏览器
              </Button>
            </nav>
          </div>
          <div className="flex items-center gap-2">
            <div className="flex gap-1 rounded-lg bg-secondary p-1">
              {PRESETS.map((p) => (
                <Button
                  key={p}
                  size="sm"
                  variant={filters.preset === p ? 'default' : 'ghost'}
                  onClick={() => setFilters({ preset: p })}
                  className="px-3 font-mono"
                >
                  {p}
                </Button>
              ))}
            </div>
            <ThemeToggle />
          </div>
        </header>

        {view === 'browser' ? (
          <BrowserPanel preset={filters.preset} />
        ) : isOverview ? (
          <>
        {(isInitialLoading || overview.isError || dashboard.isError) && (
          <div className="mt-4 rounded-md border border-border bg-muted px-3 py-2 text-sm text-muted-foreground">
            {isInitialLoading ? (
              <>
                正在加载 {providerLabel(selectedProvider ?? 'claude')} 数据，冷缓存首次构建可能需要几十秒。
              </>
            ) : (
              <span className="text-destructive">数据加载失败，请检查后端日志或缩小时间范围后重试。</span>
            )}
          </div>
        )}

        <div className="mt-4">
          <TopFilterBar />
        </div>

        <section className="mt-6 grid grid-cols-2 gap-3 md:grid-cols-4">
          {overview.isLoading || !s || !trend
            ? Array.from({ length: 4 }).map((_, i) => (
                <Skeleton key={i} className="h-[112px] rounded-lg" />
              ))
            : (
              <>
                <KpiCard label="消息" value={s.messages.toLocaleString()} spark={trend.messages} />
                <KpiCard
                  label="会话"
                  value={s.sessions.toLocaleString()}
                  spark={trend.sessions}
                />
                <KpiCard
                  label="失败率"
                  value={s.failure_rate.toFixed(2)}
                  unit="%"
                  deltaGoodWhenUp={false}
                  spark={trend.failures}
                />
                <KpiCard label="Token" value={compact(s.tokens)} spark={trend.tokens} />
              </>
            )}
        </section>

        <h2 className="mt-8 text-lg font-semibold font-serif tracking-tight">诊断建议</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          基于当前时间范围与过滤条件的诊断、证据与建议动作。
        </p>
        <section className="mt-3">
          <DiagnosticList />
        </section>

        <h2 className="mt-8 text-lg font-semibold font-serif tracking-tight">证据下钻</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          失败、命令、Token、Session、工具明细，跟随当前过滤条件。
        </p>
        <section className="mt-3">
          <DrilldownPanel />
        </section>

        <h2 className="mt-8 text-lg font-semibold font-serif tracking-tight">使用</h2>
        <section className="mt-3 grid grid-cols-1 gap-4 xl:grid-cols-2">
          <div className="xl:col-span-2">
            <DailyTrendChart
              trend={dashboard.data?.daily_trend}
              loading={dashboard.isLoading}
            />
          </div>
          <CommandsChart data={dashboard.data?.commands} loading={dashboard.isLoading} />
          <ProjectChart
            data={dashboard.data?.project_stats?.projects}
            loading={dashboard.isLoading}
          />
          <WeekdayChart stats={dashboard.data?.weekday_stats} loading={dashboard.isLoading} />
          <ModelChart data={dashboard.data?.model_usage} loading={dashboard.isLoading} />
          <div className="xl:col-span-2">
            <WorkHoursChart
              stats={dashboard.data?.work_hours_stats}
              loading={dashboard.isLoading}
            />
          </div>
        </section>

        <h2 className="mt-8 text-lg font-semibold font-serif tracking-tight">质量</h2>
        <section className="mt-3 grid grid-cols-1 gap-4 xl:grid-cols-2">
          <ToolModelFailureChart
            data={dashboard.data?.tool_analysis}
            loading={dashboard.isLoading}
          />
          <FailureReasonChart
            data={dashboard.data?.failure_analysis}
            loading={dashboard.isLoading}
          />
          <CommandFileChart
            data={dashboard.data?.command_analysis}
            loading={dashboard.isLoading}
          />
          <FileAnalysisChart data={dashboard.data?.file_analysis} loading={dashboard.isLoading} />
          <div className="xl:col-span-2">
            <ToolPerformanceChart
              data={dashboard.data?.tool_performance}
              loading={dashboard.isLoading}
            />
          </div>
        </section>

        <h2 className="mt-8 text-lg font-semibold font-serif tracking-tight">成本</h2>
        <section className="mt-3 grid grid-cols-1 gap-4 xl:grid-cols-2">
          <div className="xl:col-span-2">
            <CostAnalysisChart
              data={dashboard.data?.cost_analysis}
              loading={dashboard.isLoading}
              capabilities={dashboard.data?.provider_capabilities}
            />
          </div>
          <div className="xl:col-span-2">
            <CacheDimensionChart
              data={dashboard.data?.cost_analysis}
              loading={dashboard.isLoading}
              capabilities={dashboard.data?.provider_capabilities}
            />
          </div>
          <ContextStatsChart data={dashboard.data?.cost_analysis?.context} loading={dashboard.isLoading} />
        </section>

        <h2 className="mt-8 text-lg font-semibold font-serif tracking-tight">运行时</h2>
        <section className="mt-3 grid grid-cols-1 gap-4 xl:grid-cols-2">
          <SessionChart stats={dashboard.data?.sessions} loading={dashboard.isLoading} />
          <SessionAnalysisChart
            data={dashboard.data?.session_analysis}
            loading={dashboard.isLoading}
          />
          {showAgentAnalysis && (
            <AgentChart data={dashboard.data?.agent_analysis} loading={dashboard.isLoading} />
          )}
          <TaskPlanChart data={dashboard.data?.task_plan_analysis} loading={dashboard.isLoading} />
          <EventHookChart data={dashboard.data?.event_analysis} loading={dashboard.isLoading} />
          <HookStatChart data={dashboard.data?.event_analysis} loading={dashboard.isLoading} />
          {showSkillAnalysis && (
            <SkillAnalysisChart data={dashboard.data?.skill_analysis} loading={dashboard.isLoading} />
          )}
          <div className="xl:col-span-2">
            <RuntimeToolsChart
              data={dashboard.data?.runtime_tools}
              loading={dashboard.isLoading}
            />
          </div>
        </section>

        {overview.isError && (
          <p className="mt-4 text-sm text-destructive">
            概览加载失败，请确认后端 /api 可达。
          </p>
        )}
          </>
        ) : (
          <>
            <div className="mt-4">
              <CompareFilterBar />
            </div>
            <section className="mt-4">
              <PromptComparePanel />
            </section>
            <section className="mt-4">
              <CommandComparePanel />
            </section>
          </>
        )}
      </div>
    </div>
  )
}

function providerLabel(provider: string): string {
  if (provider === 'codex') return 'Codex'
  if (provider === 'claude') return 'Claude Code'
  if (provider === 'opencode') return 'OpenCode'
  if (provider === 'pi') return 'Pi'
  if (provider === 'zcode') return 'ZCode'
  if (provider === 'qoder') return 'Qoder'
  if (provider === 'dsh') return 'DSH'
  if (provider === 'all') return '全渠道合并'
  return provider
}

function hasNonMainAgentData(agentAnalysis: { agents?: Array<{ agent_id?: string; is_sidechain?: boolean }>; sidechain_tool_calls?: number } | undefined): boolean {
  if (!agentAnalysis) return false
  if ((agentAnalysis.sidechain_tool_calls ?? 0) > 0) return true
  return (agentAnalysis.agents ?? []).some((agent) => agent.is_sidechain || (agent.agent_id && agent.agent_id !== 'main'))
}

function compact(n: number): string {
  if (n >= 1e9) return (n / 1e9).toFixed(1) + 'B'
  if (n >= 1e6) return (n / 1e6).toFixed(1) + 'M'
  if (n >= 1e3) return (n / 1e3).toFixed(1) + 'k'
  return n.toLocaleString()
}

export default App

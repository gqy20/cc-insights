import { demo, t } from '@/i18n'
import { useDashboardData } from '@/api/hooks'
import { useFilters } from '@/hooks/useFilters'
import type { Filters } from '@/api/types'
import { Button } from '@/components/ui/button'
import { modelOptionLabel } from '@/lib/utils'

const fieldClass =
  'h-9 min-w-[150px] flex-1 rounded-md border border-input bg-background px-3 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

// §3.4 顶部 filter 条：项目搜索 + 工具/模型/原因下拉（候选来自当前 dashboard 数据）。
export function TopFilterBar() {
  const [filters, setFilters] = useFilters()
  // 候选用 preset-only 数据（不受当前 filter 影响），避免选中某项后候选缩水、无法直接切换。
  const cq = useDashboardData({ preset: filters.preset, provider: filters.provider })

  const models = (cq.data?.model_usage ?? []).map((m) => ({
    value: m.model,
    label: modelOptionLabel(m.model, m.model_name),
  }))
  const tools = (cq.data?.tool_analysis?.tools ?? [])
    .map((t) => t.tool)
    .filter((t): t is string => !!t)
  const reasons = (cq.data?.failure_analysis?.by_reason ?? []).map((r) => r.reason)

  const hasFilter = (['project', 'tool', 'model', 'reason'] as const).some((k) => filters[k])

  return (
    <div className="flex flex-wrap items-center gap-2">
      <select
        value={filters.provider ?? cq.data?.provider ?? 'claude'}
        onChange={(e) => setFilters({ provider: (e.target.value || undefined) as Filters['provider'] })}
        className={fieldClass}
      >
        <option value="claude">Claude Code</option>
        <option value="codex">Codex</option>
        {!demo && (<>
          <option value="opencode">OpenCode</option>
          <option value="pi">Pi</option>
          <option value="zcode">ZCode</option>
          <option value="qoder">Qoder</option>
          <option value="dsh">DeepSeek Harness</option>
        </>)}
        <option value="all">{t("全渠道合并", "All providers")}</option>
      </select>

      <input
        type="search"
        value={filters.project ?? ''}
        onChange={(e) => setFilters({ project: e.target.value || undefined } as Partial<Filters>)}
        placeholder={t("项目过滤", "Filter projects")}
        className={fieldClass}
      />

      <select
        value={filters.tool ?? ''}
        onChange={(e) => setFilters({ tool: e.target.value || undefined } as Partial<Filters>)}
        className={fieldClass}
      >
        <option value="">{t("全部工具", "All tools")}</option>
        {tools.map((t) => (
          <option key={t} value={t}>
            {t}
          </option>
        ))}
      </select>

      <select
        value={filters.model ?? ''}
        onChange={(e) => setFilters({ model: e.target.value || undefined } as Partial<Filters>)}
        className={fieldClass}
      >
        <option value="">{t("全部模型", "All models")}</option>
        {models.map((m) => (
          <option key={m.value} value={m.value}>
            {m.label}
          </option>
        ))}
      </select>

      <select
        value={filters.reason ?? ''}
        onChange={(e) => setFilters({ reason: e.target.value || undefined } as Partial<Filters>)}
        className={fieldClass}
      >
        <option value="">{t("全部原因", "All reasons")}</option>
        {reasons.map((r) => (
          <option key={r} value={r}>
            {r}
          </option>
        ))}
      </select>

      {hasFilter && (
        <Button
          variant="ghost"
          size="sm"
          onClick={() =>
            setFilters({ project: undefined, tool: undefined, model: undefined, reason: undefined })
          }
        >
          {t("清空", "Clear")}
        </Button>
      )}
    </div>
  )
}

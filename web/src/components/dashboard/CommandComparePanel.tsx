import { demo, t } from '@/i18n'
import { useEffect, useMemo, useState } from 'react'
import { useCommandCompare } from '@/api/hooks'
import { useFilters } from '@/hooks/useFilters'
import type { CommandCompareStratum } from '@/api/types'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

const PROVIDER_LABELS: Record<string, string> = {
  claude: 'Claude Code',
  codex: 'Codex',
  opencode: 'OpenCode',
  pi: 'Pi',
  zcode: 'ZCode',
  qoder: 'Qoder',
  dsh: 'DeepSeek Harness',
}

function providerLabel(provider: string): string {
  return PROVIDER_LABELS[provider] ?? provider
}

function stratumKey(row: CommandCompareStratum): string {
  return `${row.project}\u0000${row.model}\u0000${row.family}`
}

const MAX_ROWS = 300

export function CommandComparePanel() {
  const [filters] = useFilters()
  const filterKey = `${filters.preset}|${filters.start ?? ''}|${filters.end ?? ''}|${filters.project ?? ''}|${filters.model ?? ''}`
  const [nonce, setNonce] = useState(0)
  const q = useCommandCompare(filters, true, nonce, nonce > 0)
  const [family, setFamily] = useState('')
  const [onlyComparable, setOnlyComparable] = useState(!demo)

  useEffect(() => {
    setNonce(0)
  }, [filterKey])

  const rows = q.data?.strata ?? []
  const families = useMemo(
    () => Array.from(new Set(rows.map((r) => r.family))).sort(),
    [rows],
  )
  const visible = useMemo(() => {
    const base = rows.filter((r) => !family || r.family === family)
    if (!onlyComparable) return base
    // 同一 项目+模型+命令族 至少覆盖两个渠道才算可横向对比的分层。
    const providersByKey = new Map<string, Set<string>>()
    for (const row of base) {
      const key = stratumKey(row)
      const set = providersByKey.get(key) ?? new Set<string>()
      set.add(row.provider)
      providersByKey.set(key, set)
    }
    return base.filter((row) => (providersByKey.get(stratumKey(row))?.size ?? 0) >= 2)
  }, [rows, family, onlyComparable])
  const limited = visible.slice(0, MAX_ROWS)
  const minSample = q.data?.min_sample_calls ?? 20
  const capabilities = q.data?.provider_capabilities ?? []
  const capabilityByProvider = new Map(capabilities.map((c) => [c.provider, c]))

  return (
    <Card>
      <CardHeader className="flex-row flex-nowrap items-center justify-between gap-3 space-y-0 border-b py-3">
        <div className="flex min-w-0 items-baseline gap-2">
          <CardTitle className="shrink-0 text-base">{t("跨渠道命令失败率", "Command failure rates by provider")}</CardTitle>
          <span className="truncate text-xs text-muted-foreground">
            {t("同项目 × 同模型 × 同命令族，横向比较确认失败率。", "Compare confirmed failures for the same project, model and command family.")}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setNonce((n) => n + 1)}
            disabled={q.isFetching}
          >
            {t("刷新", "Refresh")}
          </Button>
          {(q.data?.providers ?? []).map((provider) => {
            const cap = capabilityByProvider.get(provider)
            return (
              <Badge
                key={provider}
                variant={cap?.failure_note ? 'warning' : 'secondary'}
                className="font-mono"
                title={cap
                  ? `${t("确认失败信号：", "Confirmed failures: ")}${cap.confirmed_failure_signal}${cap.failure_note ? `；${cap.failure_note}` : ''}`
                  : undefined}
              >
                {providerLabel(provider)}
              </Badge>
            )
          })}
        </div>
      </CardHeader>
      <CardContent className="p-4">
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <select
            value={family}
            onChange={(e) => setFamily(e.target.value)}
            className="h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            aria-label={t("命令族筛选", "Filter command families")}
          >
            <option value="">{t("全部命令族", "All command families")}</option>
            {families.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
          <Button
            size="sm"
            variant={onlyComparable ? 'default' : 'outline'}
            onClick={() => setOnlyComparable((v) => !v)}
          >
            {t("仅可对比分层", "Comparable groups only")}
          </Button>
          <span className="text-xs text-muted-foreground">
            {t("显示", "Showing")} {limited.length.toLocaleString()} / {visible.length.toLocaleString()} {t("条", " rows")}
            {q.data ? `${t("，共", " of ")} ${q.data.total_strata.toLocaleString()} ${t("个分层", " groups")}` : ''}
            {` ${t("· 样本门槛", "· minimum sample")} ${minSample}`}
          </span>
        </div>

        <div className="overflow-x-auto rounded-lg border">
          <table className="w-full text-sm">
            <thead className="bg-secondary text-xs text-muted-foreground">
              <tr>
                <th className="px-3 py-2 text-left font-medium">{t("渠道", "Provider")}</th>
                <th className="px-3 py-2 text-left font-medium">{t("项目", "Project")}</th>
                <th className="px-3 py-2 text-left font-medium">{t("模型", "Model")}</th>
                <th className="px-3 py-2 text-left font-medium">{t("命令族", "Command families")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("调用", "Calls")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("确认失败", "Confirmed failures")}</th>
                <th className="px-3 py-2 text-right font-medium">Missing</th>
                <th className="px-3 py-2 text-right font-medium" title={t("复合命令失败，无法确定失败步骤", "Could not identify which step failed in a compound command")}>{t("未归因", "Unattributed")}</th>
                <th className="px-3 py-2 text-left font-medium">{t("失败率", "Failure rate")}</th>
                <th className="px-3 py-2 text-left font-medium">95% CI</th>
              </tr>
            </thead>
            <tbody>
              {q.isLoading ? (
                Array.from({ length: 4 }).map((_, i) => (
                  <tr key={i} className="border-t">
                    <td colSpan={10} className="px-3 py-2">
                      <Skeleton className="h-5 w-full" />
                    </td>
                  </tr>
                ))
              ) : q.isError ? (
                <tr>
                  <td colSpan={10} className="px-3 py-6 text-center text-destructive">
                    {t("对比数据加载失败。", "Could not load comparison.")}
                  </td>
                </tr>
              ) : limited.length === 0 ? (
                <tr>
                  <td colSpan={10} className="px-3 py-6 text-center text-muted-foreground">
                    {rows.length === 0
                      ? t("当前时间范围内没有命令分层数据。", "No command groups in this period.")
                      : onlyComparable
                        ? t("当前筛选下没有跨渠道可对比分层。请放宽项目/模型过滤，或关闭「仅可对比分层」。", "No comparable groups. Broaden the project or model filters or show all groups.")
                        : t("没有符合当前命令族筛选的分层。", "No groups match this command family.")}
                  </td>
                </tr>
              ) : (
                limited.map((row, i) => (
                  <tr key={i} className="border-t hover:bg-secondary/50">
                    <td className="whitespace-nowrap px-3 py-2 font-medium">
                      {providerLabel(row.provider)}
                    </td>
                    <td className="max-w-[220px] truncate px-3 py-2 text-muted-foreground" title={row.project}>
                      {row.project}
                    </td>
                    <td className="max-w-[180px] truncate px-3 py-2 font-mono text-xs" title={row.model}>
                      {row.model}
                    </td>
                    <td className="px-3 py-2 font-mono text-xs">{row.family}</td>
                    <td className="whitespace-nowrap px-3 py-2 text-right font-mono">
                      {row.call_count.toLocaleString()}
                      {row.low_sample && (
                        <span
                          className="ml-1 text-[10px] text-warning"
                          title={`${t("调用数低于样本门槛", "Calls below minimum sample size ")} ${minSample}${t("，不参与最高失败率结论", ". Excluded from the highest failure rate ranking.")}`}
                        >
                          {t("样本少", "Small sample")}
                        </span>
                      )}
                    </td>
                    <td className="px-3 py-2 text-right font-mono">{row.failure_count.toLocaleString()}</td>
                    <td className="px-3 py-2 text-right font-mono">{row.missing_result_count.toLocaleString()}</td>
                    <td className="px-3 py-2 text-right font-mono">{(row.unattributed_count ?? 0).toLocaleString()}</td>
                    <td className="whitespace-nowrap px-3 py-2">
                      <div className="flex items-center gap-2">
                        <div className="h-1.5 w-20 overflow-hidden rounded-full bg-secondary">
                          <div
                            className={cn('h-full rounded-full', row.low_sample ? 'bg-warning' : 'bg-primary')}
                            style={{ width: `${Math.min(100, row.failure_rate)}%` }}
                          />
                        </div>
                        <span className="w-12 text-right font-mono">{row.failure_rate.toFixed(1)}%</span>
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2 font-mono text-xs text-muted-foreground">
                      {row.failure_rate_ci_low.toFixed(1)}–{row.failure_rate_ci_high.toFixed(1)}%
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>

        {visible.length > MAX_ROWS && (
          <p className="mt-2 text-xs text-muted-foreground">
            {t("仅显示前", "Showing the first")} {MAX_ROWS} {t("条，请用顶部项目/模型过滤或命令族下拉缩小范围。", " rows. Narrow your selection using the project, model or family filters.")}
          </p>
        )}

        {(q.data?.insights ?? []).length > 0 && (
          <ul className="mt-4 space-y-1 border-t pt-3 text-xs text-muted-foreground">
            {q.data!.insights.map((line, i) => (
              <li key={i}>· {line}</li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

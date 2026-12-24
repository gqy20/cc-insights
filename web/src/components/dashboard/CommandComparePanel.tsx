import { useMemo, useState } from 'react'
import { useCommandCompare } from '@/api/hooks'
import { useFilters } from '@/hooks/useFilters'
import type { CommandCompareStratum } from '@/api/types'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
  const q = useCommandCompare(filters)
  const [family, setFamily] = useState('')
  const [onlyComparable, setOnlyComparable] = useState(true)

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
      <CardHeader className="border-b pb-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <CardTitle className="text-base">跨渠道命令失败率对比</CardTitle>
            <CardDescription className="mt-1">
              同一项目、同一模型、同一命令族下横向比较各智能体的确认失败率。此面板固定比较全部渠道，不受总览页渠道选择影响；使用上方项目/模型过滤与右上角时间范围缩小范围。
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {(q.data?.providers ?? []).map((provider) => {
              const cap = capabilityByProvider.get(provider)
              return (
                <Badge
                  key={provider}
                  variant="secondary"
                  className="font-mono"
                  title={cap ? `确认失败信号: ${cap.confirmed_failure_signal}${cap.failure_note ? `；${cap.failure_note}` : ''}${cap.cache_note ? `；${cap.cache_note}` : ''}` : undefined}
                >
                  {providerLabel(provider)}
                </Badge>
              )
            })}
          </div>
        </div>
      </CardHeader>
      <CardContent className="p-4">
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <select
            value={family}
            onChange={(e) => setFamily(e.target.value)}
            className="h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            aria-label="命令族筛选"
          >
            <option value="">全部命令族</option>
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
            仅可对比分层
          </Button>
          <span className="text-xs text-muted-foreground">
            显示 {limited.length.toLocaleString()} / {visible.length.toLocaleString()} 条
            {q.data ? `，共 ${q.data.total_strata.toLocaleString()} 个分层` : ''}
            {` · 样本门槛 ${minSample}`}
          </span>
        </div>

        <div className="overflow-x-auto rounded-lg border">
          <table className="w-full text-sm">
            <thead className="bg-secondary text-xs text-muted-foreground">
              <tr>
                <th className="px-3 py-2 text-left font-medium">渠道</th>
                <th className="px-3 py-2 text-left font-medium">项目</th>
                <th className="px-3 py-2 text-left font-medium">模型</th>
                <th className="px-3 py-2 text-left font-medium">命令族</th>
                <th className="px-3 py-2 text-right font-medium">调用</th>
                <th className="px-3 py-2 text-right font-medium">确认失败</th>
                <th className="px-3 py-2 text-right font-medium">Missing</th>
                <th className="px-3 py-2 text-left font-medium">失败率</th>
                <th className="px-3 py-2 text-left font-medium">95% CI</th>
              </tr>
            </thead>
            <tbody>
              {q.isLoading ? (
                Array.from({ length: 4 }).map((_, i) => (
                  <tr key={i} className="border-t">
                    <td colSpan={9} className="px-3 py-2">
                      <Skeleton className="h-5 w-full" />
                    </td>
                  </tr>
                ))
              ) : q.isError ? (
                <tr>
                  <td colSpan={9} className="px-3 py-6 text-center text-destructive">
                    对比数据加载失败。
                  </td>
                </tr>
              ) : limited.length === 0 ? (
                <tr>
                  <td colSpan={9} className="px-3 py-6 text-center text-muted-foreground">
                    {rows.length === 0
                      ? '当前时间范围内没有命令分层数据。'
                      : onlyComparable
                        ? '当前筛选下没有跨渠道可对比的命令分层（需要同一项目、模型、命令族至少覆盖两个渠道）。可放宽顶部项目/模型过滤，或关闭「仅可对比分层」。'
                        : '没有符合当前命令族筛选的分层。'}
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
                          title={`调用数低于样本门槛 ${minSample}，不参与最高失败率结论`}
                        >
                          样本少
                        </span>
                      )}
                    </td>
                    <td className="px-3 py-2 text-right font-mono">{row.failure_count.toLocaleString()}</td>
                    <td className="px-3 py-2 text-right font-mono">{row.missing_result_count.toLocaleString()}</td>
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
            仅显示前 {MAX_ROWS} 条，请用顶部项目/模型过滤或命令族下拉缩小范围。
          </p>
        )}

        {(q.data?.insights ?? []).length > 0 && (
          <ul className="mt-4 space-y-1 border-t pt-3 text-xs text-muted-foreground">
            {q.data!.insights.map((line, i) => (
              <li key={i}>· {line}</li>
            ))}
          </ul>
        )}

        {capabilities.length > 0 && (
          <details className="mt-3 text-xs text-muted-foreground">
            <summary className="cursor-pointer select-none">已纳入渠道的统计口径</summary>
            <ul className="mt-2 space-y-1">
              {capabilities.map((cap) => (
                <li key={cap.provider}>
                  · {providerLabel(cap.provider)}：确认失败信号 = <span className="font-mono">{cap.confirmed_failure_signal}</span>
                  {cap.failure_note ? `；${cap.failure_note}` : ''}
                  {cap.cache_note ? `；${cap.cache_note}` : ''}
                </li>
              ))}
            </ul>
          </details>
        )}
      </CardContent>
    </Card>
  )
}

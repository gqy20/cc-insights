import { t } from '@/i18n'
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import type { EventAnalysisData, HookStat } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

function fmtMs(ms?: number): string {
  if (!ms || ms <= 0) return '-'
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`
  return `${Math.round(ms)}ms`
}

function fmtRate(rate?: number): string {
  if (rate == null) return '-'
  return `${rate.toFixed(1)}%`
}

function HookTooltip({ active, payload }: {
  active?: boolean
  payload?: Array<{ payload: HookStat }>
}) {
  if (!active || !payload?.length) return null
  const h = payload[0].payload
  return (
    <div style={tooltipStyle} className="space-y-0.5 p-2">
      <div className="font-mono text-[11px] text-muted-foreground">
        {h.hook_name}
        {h.hook_event ? ` · ${h.hook_event}` : ''}
      </div>
      <div className="text-foreground">
        {t("总", "Total")} {h.total_count ?? 0}{t("：成功", " · success ")} {h.success_count ?? 0} {t("/ 取消", "/ cancelled")}{' '}
        {h.cancelled_count ?? 0} {t("/ 失败", "/ failed")} {h.error_count ?? 0}
      </div>
      <div className="text-foreground">
        {t("失败率", "Failure rate")} <strong>{fmtRate(h.failure_rate)}</strong> {t("· 平均耗时", "· average duration")}{' '}
        <strong>{fmtMs(h.avg_duration_ms)}</strong> {t("· 涉及", "· affected")}{' '}
        <strong>{h.session_count ?? 0}</strong> session
      </div>
      {h.last_error ? (
        <div className="max-w-[280px] truncate text-destructive">{h.last_error}</div>
      ) : null}
    </div>
  )
}

export function HookStatChart({
  data,
  loading,
}: {
  data?: EventAnalysisData
  loading?: boolean
}) {
  // 按失败率降序，失败率相同则按总次数，取 Top 12
  const rows = (data?.hooks ?? [])
    .filter((h) => (h.total_count ?? 0) > 0)
    .slice()
    .sort((a, b) => {
      const dr = (b.failure_rate ?? 0) - (a.failure_rate ?? 0)
      if (Math.abs(dr) > 0.05) return dr
      return (b.total_count ?? 0) - (a.total_count ?? 0)
    })
    .slice(0, 12)
  const has = rows.length > 0

  const totalCalls = rows.reduce((s, h) => s + (h.total_count ?? 0), 0)
  const unstable = rows.reduce<HookStat | undefined>((top, h) => {
    if (!top) return h
    return (h.failure_rate ?? 0) > (top.failure_rate ?? 0) ? h : top
  }, undefined)
  const slowest = rows.reduce<HookStat | undefined>((top, h) => {
    if (!top) return h
    return (h.avg_duration_ms ?? 0) > (top.avg_duration_ms ?? 0) ? h : top
  }, undefined)

  return (
    <ChartCard
      title={t("Hook 运行时间与效果", "Hook execution")}
      description={t("每个 hook 的成功/取消/失败分布与平均耗时。", "Successes, cancellations, failures and mean time per hook.")}
      insight={
        has ? (
          <>
            {t("共", "Total")} <strong>{totalCalls.toLocaleString()}</strong> {t("次调用；最不稳定", " calls. Least reliable")}{' '}
            <strong className="font-mono">{unstable?.hook_name}</strong>{t("（失败率", " (failure rate ")}{' '}
            {fmtRate(unstable?.failure_rate)}{t("，涉及", ", affecting ")} {unstable?.session_count ?? 0} session{t('）', ')')}
            {slowest && slowest !== unstable ? (
              <>
                {t("，最慢", ". Slowest ")} <strong className="font-mono">{slowest.hook_name}</strong>{t('（', ' (')}
                {fmtMs(slowest.avg_duration_ms)}{t('）', ')')}
              </>
            ) : null}
            {t('。', '. ')}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有 hook 执行数据。", "No hook activity in this period.")
        )
      }
      height={340}
    >
      {has ? (
        <ResponsiveContainer width="100%" height="100%">
          <BarChart layout="vertical" data={rows} margin={{ top: 4, right: 16, bottom: 4, left: 8 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" horizontal={false} />
            <XAxis type="number" stroke="rgb(var(--muted-foreground))" fontSize={11} tickLine={false} axisLine={false} />
            <YAxis
              type="category"
              dataKey="hook_name"
              width={120}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip content={<HookTooltip />} cursor={{ fill: 'rgb(var(--accent) / 0.3)' }} />
            <Bar dataKey="success_count" stackId="h" name={t("成功", "Success")} fill="rgb(var(--primary))" />
            <Bar dataKey="cancelled_count" stackId="h" name={t("取消", "Cancelled")} fill="rgb(var(--muted-foreground))" radius={[0, 0, 0, 0]} />
            <Bar dataKey="error_count" stackId="h" name={t("失败", "Failed")} fill="rgb(var(--destructive))" radius={[0, 4, 4, 0]} />
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有 hook 执行数据。", "No hook activity in this period.")} />
      )}
    </ChartCard>
  )
}

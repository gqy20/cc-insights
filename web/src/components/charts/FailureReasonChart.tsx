import { t } from '@/i18n'
import { useState } from 'react'
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import type { FailureAnalysisData } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

export function FailureReasonChart({
  data,
  loading,
}: {
  data?: FailureAnalysisData
  loading?: boolean
}) {
  const [showNature, setShowNature] = useState(false)
  const groups = data?.by_nature ?? []
  const nature = showNature && groups.length > 0
  const rows = nature
    ? groups.map(({ name, count }) => ({ reason: name, count }))
    : (data?.by_reason ?? []).slice().sort((a, b) => b.count - a.count).slice(0, 15)
  const has = rows.length > 0
  const total = data?.total_failures ?? rows.reduce((s, x) => s + x.count, 0)
  const top = rows[0]

  return (
    <ChartCard
      title={nature ? t("确认失败性质", "Failure types") : t("失败原因", "Failure reasons")}
      description={nature ? t("每次确认失败只计入一种性质，分类由错误信号推断。", "Each confirmed failure is assigned one type based on its error signals.") : t("按原因、类别拆解失败来源。", "Failures by category and reason.")}
      insight={
        has ? (
          <>
            {groups.length > 0 && (
              <button type="button" className="mr-2 underline underline-offset-2" onClick={() => setShowNature(!nature)}>
                {nature ? t("查看原始原因", "Show original reasons") : t("按性质查看", "Group by type")}
              </button>
            )}
            {t("共", "Total")} <strong>{total.toLocaleString()}</strong> {t("次失败，", " failures. ")}{nature ? t("最多的性质", "Most frequent type") : t("主因", "Main reason")}{' '}
            <strong className="font-mono">{top.reason}</strong>{t('（', ' (')}{top.count} {t("次）。", " times).")}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有失败原因细分数据。", "No failure breakdown in this period.")
        )
      }
      height={420}
    >
      {has ? (
        <ResponsiveContainer width="100%" height="100%">
          <BarChart layout="vertical" data={rows} margin={{ top: 4, right: 16, bottom: 4, left: 8 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" horizontal={false} />
            <XAxis type="number" stroke="rgb(var(--muted-foreground))" fontSize={11} tickLine={false} axisLine={false} />
            <YAxis
              type="category"
              dataKey="reason"
              width={120}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip contentStyle={tooltipStyle} cursor={{ fill: 'rgb(var(--destructive) / 0.15)' }} />
            <Bar dataKey="count" name={t("次数", "Count")} fill="rgb(var(--destructive))" radius={[0, 4, 4, 0]} />
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有失败原因细分数据。", "No failure breakdown in this period.")} />
      )}
    </ChartCard>
  )
}

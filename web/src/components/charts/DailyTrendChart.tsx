import { t } from '@/i18n'
import {
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import type { DailyTrend } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

interface Props {
  trend?: DailyTrend
  loading?: boolean
}

export function DailyTrendChart({ trend, loading }: Props) {
  const hasData = !!trend && trend.counts.length > 0
  const rows = hasData
    ? trend.dates.map((d, i) => ({
        date: d,
        count: trend.counts[i],
        cacheRead: trend.cache_read?.[i] ?? 0,
        cacheWrite: trend.cache_write?.[i] ?? 0,
        cacheRatio: trend.cache_read_ratio?.[i] ?? 0,
      }))
    : []
  const total = hasData ? trend.counts.reduce((a, b) => a + b, 0) : 0
  const avg = hasData ? Math.round(total / trend.counts.length) : 0
  const peakIdx = hasData ? trend.counts.indexOf(Math.max(...trend.counts)) : -1
  const hasCache = rows.some((row) => row.cacheRatio > 0)
  const latestRatio = hasCache ? rows[rows.length - 1].cacheRatio : 0

  return (
    <ChartCard
      title={t("每日活动与缓存趋势", "Daily activity and cache trends")}
      description={t("按日期汇总消息量，并叠加缓存读占比，观察活跃峰值与缓存复用走势。", "Compare daily message volume with the share of input read from cache.")}
      insight={
        hasData ? (
          <>
            {t("共", "Total")} <strong>{total.toLocaleString()}</strong> {t("条，日均", " messages, daily average ")}{' '}
            <strong>{avg.toLocaleString()}</strong>{t("，峰值在", ". Peak")}{' '}
            <strong>{trend.dates[peakIdx]}</strong>
            {hasCache ? (
              <>
                {t("，最近一天缓存读占比", ". Latest cache read share ")} <strong>{latestRatio.toFixed(1)}%</strong>{t('。', '. ')}
              </>
            ) : (
              t('。', '.')
            )}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有活动消息。", "No messages in this period.")
        )
      }
    >
      {hasData ? (
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={rows} margin={{ top: 8, right: 16, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" vertical={false} />
            <XAxis
              dataKey="date"
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
              minTickGap={24}
            />
            <YAxis
              yAxisId="messages"
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
              width={40}
            />
            {hasCache && (
              <YAxis
                yAxisId="cache"
                orientation="right"
                domain={[0, 100]}
                stroke="rgb(var(--muted-foreground))"
                fontSize={11}
                tickLine={false}
                axisLine={false}
                width={44}
                tickFormatter={(value: number) => `${value}%`}
              />
            )}
            <Tooltip
              contentStyle={{
                background: 'rgb(var(--card))',
                border: '1px solid rgb(var(--border))',
                borderRadius: 8,
                fontSize: 12,
              }}
              labelStyle={{ color: 'rgb(var(--foreground))' }}
              formatter={(value: number, name: string) =>
                name === t("缓存读占比", "Cache read share") ? [`${Number(value).toFixed(1)}%`, name] : [value, name]
              }
            />
            <Legend wrapperStyle={{ fontSize: 11 }} />
            <Line
              yAxisId="messages"
              type="monotone"
              dataKey="count"
              name={t("消息数", "Messages")}
              stroke="rgb(var(--primary))"
              strokeWidth={2}
              dot={false}
              activeDot={{ r: 4 }}
            />
            {hasCache && (
              <Line
                yAxisId="cache"
                type="monotone"
                dataKey="cacheRatio"
                name={t("缓存读占比", "Cache read share")}
                stroke="rgb(22 163 74)"
                strokeWidth={2}
                strokeDasharray="4 3"
                dot={false}
                activeDot={{ r: 4 }}
              />
            )}
          </LineChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有活动消息。", "No messages in this period.")} />
      )}
    </ChartCard>
  )
}

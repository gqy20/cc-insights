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
import type { RuntimeToolSignal } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

// runtime_tools 来自 debug 日志，无 debug 数据时为空。
export function RuntimeToolsChart({
  data,
  loading,
}: {
  data?: RuntimeToolSignal[]
  loading?: boolean
}) {
  const rows = (data ?? [])
    .slice()
    .sort((a, b) => (b.count ?? 0) - (a.count ?? 0))
    .slice(0, 15)
  const has = rows.length > 0

  return (
    <ChartCard
      title={t("Runtime 工具信号", "Runtime tool signals")}
      description={t("从 debug 日志补充的 MCP runtime 工具信号（不代表完整工具调用口径）。", "Additional MCP activity from debug logs. Coverage may be incomplete.")}
      coverage={has ? undefined : t("无 debug 日志", "No debug logs")}
      coverageTone={has ? 'default' : 'warning'}
      insight={
        has
          ? `${t("共", "Total")} ${rows.length} ${t("个 runtime 工具信号。", " runtime tool signals.")}`
          : loading
            ? t("加载中…", "Loading…")
            : t("该时间范围内没有 Runtime 工具信号（debug 日志缺失）。", "No runtime tool signals. Debug logs are missing.")
      }
      height={has ? 340 : 220}
    >
      {has ? (
        <ResponsiveContainer width="100%" height="100%">
          <BarChart layout="vertical" data={rows} margin={{ top: 4, right: 16, bottom: 4, left: 8 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" horizontal={false} />
            <XAxis type="number" stroke="rgb(var(--muted-foreground))" fontSize={11} tickLine={false} axisLine={false} />
            <YAxis
              type="category"
              dataKey="tool"
              width={150}
              stroke="rgb(var(--muted-foreground))"
              fontSize={10}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip contentStyle={tooltipStyle} cursor={{ fill: 'rgb(var(--accent) / 0.3)' }} />
            <Bar dataKey="count" name={t("信号数", "Signals")} fill="rgb(var(--primary))" radius={[0, 4, 4, 0]} />
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("debug 日志缺失，无 runtime 工具信号。", "No runtime signals available without debug logs.")} />
      )}
    </ChartCard>
  )
}

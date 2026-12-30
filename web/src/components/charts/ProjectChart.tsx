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
import type { ProjectStatItem } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

function basename(p: string): string {
  const segs = p.replace(/\/+$/, '').split('/')
  const name = segs[segs.length - 1] || p
  return name.length > 22 ? name.slice(0, 21) + '…' : name
}

export function ProjectChart({
  data,
  loading,
}: {
  data?: ProjectStatItem[]
  loading?: boolean
}) {
  const has = !!data && data.length > 0
  const top = has ? [...data].sort((a, b) => b.message_count - a.message_count).slice(0, 12) : []
  const rows = top.map((p) => ({ ...p, name: basename(p.project) }))

  return (
    <ChartCard
      title={t("项目活跃度", "Project activity")}
      description={t("项目维度的消息量与会话活跃排名。", "Project ranking by messages and sessions.")}
      insight={
        has ? (
          <>
            {t("最活跃", "Most active")} <strong className="font-mono">{basename(top[0].project)}</strong>{t('：', ': ')}
            <strong>{top[0].message_count.toLocaleString()}</strong> {t("条消息。", " messages.")}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有项目活跃数据。", "No project activity in this period.")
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
              dataKey="name"
              width={110}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip
              contentStyle={tooltipStyle}
              cursor={{ fill: 'rgb(var(--accent) / 0.3)' }}
              formatter={(v: number) => [v.toLocaleString(), t("消息", "Messages")]}
              labelFormatter={(_, p) => p?.[0]?.payload?.project ?? ''}
            />
            <Bar dataKey="message_count" name={t("消息", "Messages")} fill="rgb(var(--primary))" radius={[0, 4, 4, 0]} />
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有项目活跃数据。", "No project activity in this period.")} />
      )}
    </ChartCard>
  )
}

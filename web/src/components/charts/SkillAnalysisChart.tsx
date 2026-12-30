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
import type { SkillAnalysisData } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

export function SkillAnalysisChart({
  data,
  loading,
}: {
  data?: SkillAnalysisData
  loading?: boolean
}) {
  // 只展示有实际调用的 skill，按 invocation_count 排行
  const rows = (data?.skills ?? [])
    .filter((s) => (s.invocation_count ?? 0) > 0)
    .slice()
    .sort((a, b) => (b.invocation_count ?? 0) - (a.invocation_count ?? 0))
    .slice(0, 12)
  const has = rows.length > 0
  const installed = data?.total_installed ?? 0
  const total = data?.total_invocations ?? 0

  return (
    <ChartCard
      title={t("Skill 使用", "Skill usage")}
      description={t("按 invocation_count 排序的 Skill 调用排行。", "Skills ranked by invocation count.")}
      insight={
        has ? (
          <>
            {t("已安装", "Installed")} <strong>{installed}</strong> {t("个 Skill，共调用", " skills, calls ")}{' '}
            <strong>{total.toLocaleString()}</strong> {t("次；最频繁", " times. Most frequent")}{' '}
            <strong className="font-mono">{rows[0].name}</strong>{t('（', ' (')}{rows[0].invocation_count}{t('）。', '). ')}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有 Skill 调用。", "No skill invocations in this period.")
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
              dataKey="name"
              width={150}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip
              contentStyle={tooltipStyle}
              cursor={{ fill: 'rgb(var(--accent) / 0.3)' }}
              formatter={(v: number) => [v.toLocaleString(), t("调用", "Calls")]}
            />
            <Bar dataKey="invocation_count" name={t("调用", "Calls")} fill="rgb(var(--primary))" radius={[0, 4, 4, 0]} />
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有 Skill 调用。", "No skill invocations in this period.")} />
      )}
    </ChartCard>
  )
}

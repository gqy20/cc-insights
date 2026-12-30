import { t } from '@/i18n'
import { useEffect, useMemo, useState } from 'react'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { usePromptCompare } from '@/api/hooks'
import { useFilters } from '@/hooks/useFilters'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

const COLORS = [
  'rgb(217 119 6)',
  'rgb(22 163 74)',
  'rgb(124 58 237)',
  'rgb(239 68 68)',
  'rgb(14 165 233)',
  'rgb(234 88 12)',
  'rgb(16 185 129)',
  'rgb(168 85 247)',
  'rgb(236 72 153)',
  'rgb(100 116 139)',
]

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

const PROVIDER_LABELS: Record<string, string> = {
  claude: 'Claude Code',
  codex: 'Codex',
  opencode: 'OpenCode',
  pi: 'Pi',
  zcode: 'ZCode',
  qoder: 'Qoder',
  dsh: 'DeepSeek Harness',
}

function channelLabel(provider: string): string {
  const [base, sub] = provider.split(':')
  const label = PROVIDER_LABELS[base] ?? base
  return sub ? `${label} ${t("子代理", "Subagent")}` : label
}

function keyFor(provider: string): string {
  return provider.replace(/[^a-zA-Z0-9]/g, '_')
}

function compactDate(date: string): string {
  return date.slice(5)
}

function PromptTooltip({
  active,
  payload,
  label,
}: {
  active?: boolean
  payload?: Array<{ name?: string; value?: number; color?: string }>
  label?: string
}) {
  if (!active || !payload?.length) return null
  return (
    <div style={tooltipStyle}>
      <div className="mb-1 font-medium">{label}</div>
      {payload.map((item, i) => (
        <div key={i} className="flex items-center gap-2">
          <span className="h-2 w-2 rounded-full" style={{ background: item.color }} />
          <span>{item.name}</span>
          <span className="ml-auto font-mono">{Number(item.value ?? 0).toLocaleString()}</span>
        </div>
      ))}
    </div>
  )
}

export function PromptComparePanel() {
  const [filters] = useFilters()
  const filterKey = `${filters.preset}|${filters.start ?? ''}|${filters.end ?? ''}|${filters.project ?? ''}`
  const [enabled, setEnabled] = useState(false)
  const [nonce, setNonce] = useState(0)
  const q = usePromptCompare(filters, enabled, nonce, nonce > 0)
  const daily = q.data?.daily ?? []
  const channels = q.data?.channels ?? []

  useEffect(() => {
    setEnabled(false)
    setNonce(0)
  }, [filterKey])

  const load = () => {
    setNonce((n) => n + 1)
    setEnabled(true)
  }

  const chartData = useMemo(
    () =>
      daily.slice(-14).map((day) => {
        const row: Record<string, string | number> = { date: compactDate(day.date) }
        for (const [provider, count] of Object.entries(day.counts)) {
          row[keyFor(provider)] = count
        }
        return row
      }),
    [daily],
  )

  const hasData = channels.length > 0

  return (
    <Card>
      <CardHeader className="flex-row flex-nowrap items-center justify-between gap-3 space-y-0 border-b py-3">
        <div className="flex min-w-0 items-baseline gap-2">
          <CardTitle className="shrink-0 text-base">{t("跨渠道提示词数量", "Prompts by provider")}</CardTitle>
          <span className="truncate text-xs text-muted-foreground">
            {t("按天统计真人输入；固定比较全部渠道。", "Daily human input across all providers.")}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span className="font-mono text-xs text-muted-foreground">
            {q.data ? `${q.data.total.toLocaleString()} ${t("条", " rows")}` : t("未加载", "Not loaded")}
          </span>
          <Button
            size="sm"
            variant={q.data ? 'ghost' : 'default'}
            onClick={load}
            disabled={q.isFetching}
          >
            {q.data ? t("刷新", "Refresh") : t("加载", "Load")}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="p-4">
        {!enabled ? (
          <div className="py-12 text-center text-sm text-muted-foreground">
            {t("提示词统计需要扫描原始会话日志；点击右上角“加载”开始。", "Click Load to scan original session logs for prompts.")}
          </div>
        ) : q.isLoading ? (
          <Skeleton className="h-[220px] w-full rounded-lg" />
        ) : q.isError ? (
          <div className="py-12 text-center text-sm text-destructive">{t("提示词统计加载失败。", "Could not load prompt counts.")}</div>
        ) : !hasData ? (
          <div className="py-12 text-center text-sm text-muted-foreground">
            {t("当前筛选下没有人类提示词记录。", "No human prompts match these filters.")}
          </div>
        ) : (
          <>
            <div className="mb-3 flex flex-wrap gap-1.5">
              {channels.map((channel) => (
                <Badge key={channel.provider} variant="secondary" className="font-mono">
                  {channelLabel(channel.provider)} {channel.count.toLocaleString()}
                </Badge>
              ))}
            </div>
            <div className="h-[220px]">
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={chartData} margin={{ top: 4, right: 16, bottom: 4, left: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" vertical={false} />
                  <XAxis
                    dataKey="date"
                    stroke="rgb(var(--muted-foreground))"
                    fontSize={11}
                    tickLine={false}
                    axisLine={false}
                  />
                  <YAxis
                    allowDecimals={false}
                    stroke="rgb(var(--muted-foreground))"
                    fontSize={11}
                    tickLine={false}
                    axisLine={false}
                    width={40}
                  />
                  <Tooltip content={<PromptTooltip />} cursor={{ fill: 'rgb(var(--accent) / 0.25)' }} />
                  <Legend wrapperStyle={{ fontSize: 11 }} />
                  {channels.map((channel, index) => (
                    <Bar
                      key={channel.provider}
                      dataKey={keyFor(channel.provider)}
                      name={channelLabel(channel.provider)}
                      stackId="prompts"
                      fill={COLORS[index % COLORS.length]}
                      radius={index === channels.length - 1 ? [4, 4, 0, 0] : undefined}
                    />
                  ))}
                </BarChart>
              </ResponsiveContainer>
            </div>
          </>
        )}
      </CardContent>
    </Card>
  )
}

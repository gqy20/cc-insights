import { t } from '@/i18n'
import { useState } from 'react'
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
import type { CostAnalysisData, CostByModel, ProviderCapabilities } from '@/api/types'
import { modelLabel } from '@/lib/utils'
import { ChartCard, ChartEmpty } from './ChartCard'

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

// 成本四分类配色
const COST_COLORS = {
  input: 'rgb(217 119 6)', // amber-600 输入
  output: 'rgb(194 65 12)', // orange-700 输出
  cacheRead: 'rgb(22 163 74)', // green-600 缓存读
  cacheCreation: 'rgb(124 58 237)', // violet-600 缓存写
}

function compact(n: number): string {
  if (n >= 1e9) return (n / 1e9).toFixed(1) + 'B'
  if (n >= 1e6) return (n / 1e6).toFixed(1) + 'M'
  if (n >= 1e3) return (n / 1e3).toFixed(1) + 'k'
  return n.toLocaleString()
}

function formatMoney(n: number, currency: 'CNY' | 'USD'): string {
  const symbol = currency === 'USD' ? '$' : '¥'
  if (n >= 1000) return `${symbol}${n.toFixed(0)}`
  if (n >= 1) return `${symbol}${n.toFixed(2)}`
  return `${symbol}${n.toFixed(3)}`
}

type Metric = 'cost' | 'tokens'

export function CostAnalysisChart({
  data,
  loading,
  capabilities,
}: {
  data?: CostAnalysisData
  loading?: boolean
  capabilities?: ProviderCapabilities
}) {
  const [metric, setMetric] = useState<Metric>('cost')
  const cacheWriteAvailable = capabilities?.cache_write !== false

  // 轴标签用真实模型名（Qoder 的 model 只是内部别名）。
  const rows = (data?.by_model ?? []).slice().map((x) => ({ ...x, label: modelLabel(x.model, x.model_name) }))
  const has = rows.length > 0
  const currency = rows.some((x) => Number(x.cost_usd ?? 0) > 0) || data?.currency === 'USD' ? 'USD' : 'CNY'
  const costKey = currency === 'USD' ? 'cost_usd' : 'cost_cny'
  const inputCostKey = currency === 'USD' ? 'input_cost_usd' : 'input_cost_cny'
  const outputCostKey = currency === 'USD' ? 'output_cost_usd' : 'output_cost_cny'
  const cacheReadCostKey = currency === 'USD' ? 'cache_read_cost_usd' : 'cache_read_cost_cny'
  const cacheCreationCostKey = currency === 'USD' ? 'cache_creation_cost_usd' : 'cache_creation_cost_cny'
  const totalTokens = rows.reduce((s, x) => s + (x.total_tokens ?? 0), 0)
  const totalCost = rows.reduce((s, x) => s + Number(x[costKey] ?? 0), 0)
  const cacheReadRatio = Number(data?.totals?.cache_read_ratio ?? 0)
  const top = rows[0]
  const isCost = metric === 'cost'

  const valueOf = (x: CostByModel): number =>
    isCost ? Number(x[costKey] ?? 0) : Number(x.total_tokens ?? 0)
  const displayRows = rows
    .slice()
    .sort((a, b) => valueOf(b) - valueOf(a))
    .slice(0, 12)

  // 总成本按分类拆分（用于洞察文字）
  const breakdown = rows.reduce(
    (s, x) => ({
      input: s.input + Number(x[inputCostKey] ?? 0),
      output: s.output + Number(x[outputCostKey] ?? 0),
      cacheRead: s.cacheRead + Number(x[cacheReadCostKey] ?? 0),
      cacheCreation: s.cacheCreation + Number(x[cacheCreationCostKey] ?? 0),
    }),
    { input: 0, output: 0, cacheRead: 0, cacheCreation: 0 },
  )

  return (
    <ChartCard
      title={t("Token 成本", "Token cost")}
      description={`${t("按模型拆解 Token 消耗与", "Usage by model in ")}${currency === 'USD' ? t("美元", "USD") : t("人民币", "CNY")}${t("成本（输入/输出/缓存读", " (input/output/cache reads")}${cacheWriteAvailable ? t("/缓存写", "/writes") : ''}${t("），定位成本主力。", ").")}`}
      coverage={cacheWriteAvailable ? undefined : t("缓存写 —", "Cache writes unavailable")}
      coverageTone="warning"
      insight={
        has ? (
          <>
            {t("共", "Total")} <strong>{compact(totalTokens)}</strong> {t("Token、成本", " tokens, cost ")}{' '}
            <strong>{formatMoney(totalCost, currency)}</strong>{t("（输入", " (input ")} {formatMoney(breakdown.input, currency)} {t("/ 输出", "/ output")}{' '}
            {formatMoney(breakdown.output, currency)} {t("/ 缓存读", "/ cache reads")} {formatMoney(breakdown.cacheRead, currency)}
            {cacheWriteAvailable ? ` ${t("/ 缓存写", "/ cache writes")} ${formatMoney(breakdown.cacheCreation, currency)}` : t("/ 缓存写 —", "/ cache writes unavailable")}{t("），\n            缓存读占比", "), cache read share ")} <strong>{cacheReadRatio.toFixed(1)}%</strong>{t("，主力", ". Leading model ")}{' '}
            <strong className="font-mono">{top.label}</strong>{t('。', '. ')}
            {!cacheWriteAvailable && capabilities?.cache_note && (
              <span className="text-muted-foreground">{t('（', ' (')}{capabilities.cache_note}{t('）', ')')}</span>
            )}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有 Token 成本数据。", "No cost data in this period.")
        )
      }
      height={360}
    >
      <div className="mb-2 flex gap-1">
        {(['cost', 'tokens'] as Metric[]).map((m) => (
          <button
            key={m}
            type="button"
            onClick={() => setMetric(m)}
            className={`rounded px-2 py-0.5 text-xs transition-colors ${
              metric === m
                ? 'bg-primary text-primary-foreground'
                : 'bg-muted text-muted-foreground hover:bg-muted/80'
            }`}
          >
            {m === 'cost' ? `${t("成本", "Cost")} ${currency === 'USD' ? '$' : '¥'}` : 'Token'}
          </button>
        ))}
      </div>
      {has ? (
        <ResponsiveContainer width="100%" height="80%">
          <BarChart layout="vertical" data={displayRows} margin={{ top: 4, right: 16, bottom: 4, left: 8 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" horizontal={false} />
            <XAxis
              type="number"
              tickFormatter={(v: number) => (isCost ? formatMoney(v, currency) : compact(v))}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <YAxis
              type="category"
              dataKey="label"
              width={120}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip
              contentStyle={tooltipStyle}
              cursor={{ fill: 'rgb(var(--accent) / 0.3)' }}
              formatter={(value, name) => {
                const v = Number(value)
                return isCost ? [formatMoney(v, currency), name] : [`${compact(v)} Token`, name]
              }}
            />
            <Legend wrapperStyle={{ fontSize: 11 }} />
            {isCost ? (
              <>
                <Bar dataKey={inputCostKey} name={t("输入", "Input")} stackId="m" fill={COST_COLORS.input} />
                <Bar dataKey={outputCostKey} name={t("输出", "Output")} stackId="m" fill={COST_COLORS.output} />
                <Bar dataKey={cacheReadCostKey} name={t("缓存读", "Cache reads")} stackId="m" fill={COST_COLORS.cacheRead} />
                {cacheWriteAvailable && (
                  <Bar dataKey={cacheCreationCostKey} name={t("缓存写", "Cache writes")} stackId="m" fill={COST_COLORS.cacheCreation} />
                )}
              </>
            ) : (
              <>
                <Bar dataKey="input_tokens" name={t("输入", "Input")} stackId="m" fill={COST_COLORS.input} />
                <Bar dataKey="output_tokens" name={t("输出", "Output")} stackId="m" fill={COST_COLORS.output} />
                <Bar dataKey="cache_read_input_tokens" name={t("缓存读", "Cache reads")} stackId="m" fill={COST_COLORS.cacheRead} />
                {cacheWriteAvailable && (
                  <Bar dataKey="cache_creation_input_tokens" name={t("缓存写", "Cache writes")} stackId="m" fill={COST_COLORS.cacheCreation} />
                )}
              </>
            )}
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有 Token 成本数据。", "No cost data in this period.")} />
      )}
    </ChartCard>
  )
}

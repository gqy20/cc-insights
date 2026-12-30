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
import type { CostAnalysisData, ProviderCapabilities } from '@/api/types'
import { ChartCard, ChartEmpty } from './ChartCard'

type Dimension = 'model' | 'project' | 'session'

interface Row {
  name: string
  secondary?: string
  read: number
  write: number
  ratio: number
}

const tooltipStyle = {
  background: 'rgb(var(--card))',
  border: '1px solid rgb(var(--border))',
  borderRadius: 8,
  fontSize: 12,
}

const CACHE_COLORS = {
  read: 'rgb(22 163 74)', // green-600
  write: 'rgb(124 58 237)', // violet-600
}

function compact(n: number): string {
  if (n >= 1e9) return (n / 1e9).toFixed(1) + 'B'
  if (n >= 1e6) return (n / 1e6).toFixed(1) + 'M'
  if (n >= 1e3) return (n / 1e3).toFixed(1) + 'k'
  return n.toLocaleString()
}

function shortName(name: string): string {
  return name.length > 32 ? `${name.slice(0, 14)}…${name.slice(-14)}` : name
}

function DimensionTooltip({
  active,
  payload,
  cacheWriteAvailable,
}: {
  active?: boolean
  payload?: Array<{ payload: Row }>
  cacheWriteAvailable: boolean
}) {
  if (!active || !payload?.length) return null
  const row = payload[0].payload
  return (
    <div style={tooltipStyle}>
      <div className="mb-1 font-medium">{row.name}</div>
      {row.secondary && <div className="text-muted-foreground">{row.secondary}</div>}
      <div>{t("缓存读", "Cache reads")} {compact(row.read)}</div>
      <div>{t("缓存写", "Cache writes")} {cacheWriteAvailable ? compact(row.write) : '—'}</div>
      <div>{t("缓存读占比", "Cache read share")} {row.ratio.toFixed(1)}%</div>
    </div>
  )
}

// 缓存量的下钻视图：按模型 / 项目 / 会话拆解缓存读写与占比。
export function CacheDimensionChart({
  data,
  loading,
  capabilities,
}: {
  data?: CostAnalysisData
  loading?: boolean
  capabilities?: ProviderCapabilities
}) {
  const [dimension, setDimension] = useState<Dimension>('project')
  const cacheWriteAvailable = capabilities?.cache_write !== false

  const rows: Row[] = (() => {
    if (!data) return []
    if (dimension === 'model') {
      return (data.by_model ?? []).map((item) => ({
        name: item.model,
        read: item.cache_read_input_tokens ?? 0,
        write: item.cache_creation_input_tokens ?? 0,
        ratio: item.cache_read_ratio ?? 0,
      }))
    }
    if (dimension === 'session') {
      return (data.by_session ?? []).map((item) => ({
        name: item.session_id,
        secondary: item.project,
        read: item.cache_read_input_tokens ?? 0,
        write: item.cache_creation_input_tokens ?? 0,
        ratio: item.cache_read_ratio ?? 0,
      }))
    }
    return (data.by_project ?? []).map((item) => ({
      name: item.project,
      read: item.cache_read_input_tokens ?? 0,
      write: item.cache_creation_input_tokens ?? 0,
      ratio: item.cache_read_ratio ?? 0,
    }))
  })()

  const displayRows = rows
    .slice()
    .sort((a, b) => b.read + b.write - (a.read + a.write))
    .slice(0, 12)
  const totalRead = rows.reduce((s, row) => s + row.read, 0)
  const totalWrite = rows.reduce((s, row) => s + row.write, 0)
  const top = displayRows[0]
  const has = rows.length > 0
  const dimensionLabel = dimension === 'model' ? t("模型", "Model") : dimension === 'session' ? t("会话", "Sessions") : t("项目", "Project")

  return (
    <ChartCard
      title={t("缓存分布", "Cache breakdown")}
      description={`${t("按", "By ")}${dimensionLabel}${t("拆解缓存读", " · cache reads")}${cacheWriteAvailable ? t("/写", "/writes") : ''} ${t("token 与读取占比，定位缓存复用差异。", " in tokens and the share served from cache.")}`}
      coverage={cacheWriteAvailable ? undefined : t("缓存写 —", "Cache writes unavailable")}
      coverageTone="warning"
      insight={
        has ? (
          <>
            {t("缓存读", "Cache reads")} {compact(totalRead)} {t("/ 写", "/ writes")} {cacheWriteAvailable ? compact(totalWrite) : '—'}{t("；缓存读 Top", ". Most cache reads")} {dimensionLabel}{' '}
            <strong className="font-mono">{shortName(top.name)}</strong>{t("，占比", ", share ")}{' '}
            <strong>{top.ratio.toFixed(1)}%</strong>{t('。', '. ')}
            {!cacheWriteAvailable && capabilities?.cache_note && (
              <span className="text-muted-foreground">{t('（', ' (')}{capabilities.cache_note}{t('）', ')')}</span>
            )}
          </>
        ) : loading ? (
          t("加载中…", "Loading…")
        ) : (
          t("该时间范围内没有缓存数据。", "No cache data in this period.")
        )
      }
      height={380}
    >
      <div className="mb-2 flex gap-1">
        {(['model', 'project', 'session'] as Dimension[]).map((item) => (
          <button
            key={item}
            type="button"
            onClick={() => setDimension(item)}
            className={`rounded px-2 py-0.5 text-xs transition-colors ${
              dimension === item
                ? 'bg-primary text-primary-foreground'
                : 'bg-muted text-muted-foreground hover:bg-muted/80'
            }`}
          >
            {item === 'model' ? t("模型", "Model") : item === 'session' ? t("会话", "Sessions") : t("项目", "Project")}
          </button>
        ))}
      </div>
      {has ? (
        <ResponsiveContainer width="100%" height="84%">
          <BarChart
            layout="vertical"
            data={displayRows}
            margin={{ top: 4, right: 16, bottom: 4, left: 8 }}
          >
            <CartesianGrid strokeDasharray="3 3" stroke="rgb(var(--border))" horizontal={false} />
            <XAxis
              type="number"
              tickFormatter={compact}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <YAxis
              type="category"
              dataKey="name"
              width={160}
              tickFormatter={shortName}
              stroke="rgb(var(--muted-foreground))"
              fontSize={11}
              tickLine={false}
              axisLine={false}
            />
            <Tooltip
              content={<DimensionTooltip cacheWriteAvailable={cacheWriteAvailable} />}
              cursor={{ fill: 'rgb(var(--accent) / 0.3)' }}
            />
            <Legend wrapperStyle={{ fontSize: 11 }} />
            <Bar dataKey="read" name={t("缓存读", "Cache reads")} stackId="cache" fill={CACHE_COLORS.read} />
            {cacheWriteAvailable && (
              <Bar
                dataKey="write"
                name={t("缓存写", "Cache writes")}
                stackId="cache"
                fill={CACHE_COLORS.write}
                radius={[0, 4, 4, 0]}
              />
            )}
          </BarChart>
        </ResponsiveContainer>
      ) : (
        <ChartEmpty text={loading ? t("加载中…", "Loading…") : t("该时间范围内没有缓存数据。", "No cache data in this period.")} />
      )}
    </ChartCard>
  )
}

import { demo, t } from '@/i18n'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { Card } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { KpiCard } from './KpiCard'

type Counts = {
  navigate: number; interact: number; fetch: number; search: number; open: number; find: number
  navigation_success: number; navigation_failed: number; navigation_unknown: number
}
type LogRow = { at: string; provider: string; domain: string; project: string; tool: string; kind: string; status: string }
type Report = Counts & {
  unique_pages: number; unique_domains: number; repeat_navigations: number; without_domain: number
  days: Record<string, Counts>; domains: Record<string, Counts>; providers: Record<string, Counts>; records: LogRow[]
}
const labels: Record<string, string> = {
  navigate: t("导航", "Navigation"), interact: t("浏览器交互", "Browser actions"), fetch: t("抓取", "Fetch"), search: t("搜索", "Search"), open: t("联网打开", "Open"), find: t("页内查找", "Find on page"),
  other_web: t("其他联网", "Other network activity"), success: t("成功", "Success"), failed: t("失败", "Failed"), unknown: t("未知", "Unknown"),
}
const inputClass = 'rounded-md border border-border bg-background px-3 py-2 text-sm'
export function BrowserPanel({ preset }: { preset: string }) {
  const [provider, setProvider] = useState('all')
  const [filter, setFilter] = useState({ domain: '', project: '' })
  const { data: r, isPending, isError, refetch, isFetching } = useQuery({
    queryKey: ['browser', provider, preset, filter],
    queryFn: async () => {
      const resp = await fetch('/api/browser?' + new URLSearchParams({ provider, preset, ...filter }))
      const body = await resp.json()
      if (!resp.ok || !body.success) throw new Error(body.error || t("数据读取失败", "Could not load data"))
      return body.data as Report
    },
    retry: false, refetchOnWindowFocus: false,
  })
  const trend = Object.entries(r?.days ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([day, v]) => ({ day, ...v }))
  const hosts = Object.entries(r?.domains ?? {}).filter(([, v]) => v.navigate > 0).sort((a, b) => b[1].navigate - a[1].navigate).slice(0, 8)
  return <main className="mt-6 space-y-5">
    <header>
      <h2 className="font-serif text-2xl font-bold">{t("AI 浏览器活动", "AI browser activity")}</h2>
      <p className="mt-1 text-sm text-muted-foreground">{t("仅统计智能体日志。导航包含失败和未知结果，点击、截图、联网搜索与抓取单独计数。", "Only agent logs are counted. Navigation includes failed and unknown attempts. Clicks, screenshots, searches and fetches are counted separately.")}</p>
    </header>
    <form key={JSON.stringify(filter)} className="flex flex-wrap gap-2" onSubmit={e => {
      e.preventDefault()
      const fields = new FormData(e.currentTarget)
      setFilter({ domain: String(fields.get('domain')).trim(), project: String(fields.get('project')).trim() })
    }}>
      <select aria-label={t("智能体", "Agent")} className={inputClass} value={provider} onChange={e => setProvider(e.target.value)}>
        <option value="all">{t("全部智能体", "All agents")}</option><option value="codex">Codex</option><option value="claude">Claude Code</option>{!demo && <option value="dsh">DSH</option>}
      </select>
      <input aria-label={t("域名", "Domain")} className={inputClass} name="domain" defaultValue={filter.domain} placeholder={t("域名及其子域名", "Domain and subdomains")} />
      <input aria-label={t("项目", "Project")} className={inputClass} name="project" defaultValue={filter.project} placeholder={t("项目目录名", "Project directory")} />
      <Button type="submit">{t("筛选", "Apply")}</Button>
      <Button type="button" variant="ghost" onClick={() => { setFilter({ domain: '', project: '' }); setProvider('all') }}>{t("清除", "Clear")}</Button>
      <Button type="button" variant="outline" disabled={isFetching} onClick={() => refetch()}>{t("刷新", "Refresh")}</Button>
    </form>
    {isPending && <p role="status">{t("正在读取智能体日志，首次建立索引可能需要几分钟。", "Reading agent logs. Initial indexing may take a few minutes.")}</p>}
    {isError && <p role="alert" className="text-destructive">{t("读取失败，请检查日志目录或稍后重试。", "Could not read logs. Check the log directory or try again later.")}</p>}
    {r && <>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <KpiCard label={t("导航尝试", "Navigation attempts")} value={r.navigate} /><KpiCard label={t("已确认成功", "Confirmed successes")} value={r.navigation_success} />
        <KpiCard label={t("独立页面", "Unique pages")} value={r.unique_pages} /><KpiCard label={t("浏览器交互", "Browser actions")} value={r.interact} />
      </div>
      <p className="text-sm text-muted-foreground">{t("导航失败", "Failed navigations")} {r.navigation_failed} {t("· 结果未知", "· unknown outcomes")} {r.navigation_unknown} {t("· 可识别域名", "· known domains")} {r.unique_domains} {t("· 重复导航", "· repeat visits")} {r.repeat_navigations} {t("· 无可识别网址", "· missing URLs")} {r.without_domain}{t("。页面按去除参数与片段的地址去重。", ". Pages are deduplicated without URL parameters or fragments.")}</p>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card className="min-w-0 p-5"><h3 className="mb-4 font-semibold">{t("每日导航 · 有活动的日期", "Daily navigation · active days")}</h3>
          {r.navigate ? <ResponsiveContainer width="100%" height={220}>
            <BarChart data={trend}><CartesianGrid vertical={false} strokeDasharray="3 5" opacity={0.35}/>
              <XAxis dataKey="day" tickFormatter={v => String(v).slice(5)} fontSize={11} minTickGap={20}/>
              <YAxis allowDecimals={false} width={36} fontSize={11}/><Tooltip contentStyle={{background:'var(--background)', color:'var(--foreground)'}}/>
              <Bar dataKey="navigation_success" name={t("成功", "Success")} stackId="n" fill="#0d9488"/>
              <Bar dataKey="navigation_failed" name={t("失败", "Failed")} stackId="n" fill="#e16a56"/>
              <Bar dataKey="navigation_unknown" name={t("未知", "Unknown")} stackId="n" fill="#94a3b8"/>
            </BarChart>
          </ResponsiveContainer> : <p>{t("本范围没有导航记录", "No navigations in this period")}</p>}
        </Card>
        <Card className="p-5"><h3 className="mb-3 font-semibold">{t("导航域名排行", "Top domains")}</h3>
          {!hosts.length && <p>{t("没有可识别的导航域名", "No identifiable domains")}</p>}
          {hosts.map(([host, v]) => <button key={host} className="flex w-full items-center gap-3 py-1 text-left text-sm hover:underline" onClick={() => setFilter({ ...filter, domain: host })}>
            <span className="w-1/2 truncate" title={host}>{host}</span>
            <span className="flex-1"><span className="block h-2 rounded bg-teal-600" style={{width: String(100*v.navigate/hosts[0][1].navigate)+'%'}}/></span>
            <span className="font-mono">{v.navigate}</span>
          </button>)}
        </Card>
      </div>
      <Card className="overflow-x-auto p-5"><h3 className="mb-3 font-semibold">{t("各智能体的浏览与联网行为", "Browser and network activity by agent")}</h3>
        <table className="w-full whitespace-nowrap text-left text-sm"><thead><tr>{[t("渠道", "Provider"),t("导航", "Navigation"),t("交互", "Actions"),t("搜索", "Search"),t("联网打开", "Open"),t("页内查找", "Find on page"),t("网页抓取", "Web fetches")].map(k => <th key={k} className="pr-5">{k}</th>)}</tr></thead>
          <tbody>{Object.entries(r.providers).map(([p,v]) => <tr key={p} className="border-t"><td className="py-3 pr-4">{p}</td>{[v.navigate,v.interact,v.search,v.open,v.find,v.fetch].map((n,i) => <td key={i} className="font-mono">{n}</td>)}</tr>)}</tbody>
        </table>
      </Card>
      <Card className="overflow-x-auto p-5"><h3 className="mb-3 font-semibold">{t("活动记录 · 优先展示最近的导航，最多 100 条", "Recent activity · up to 100 records, navigation first")}</h3>
        {!r.records.length && <p>{t("当前筛选条件下没有记录", "No records match these filters")}</p>}
        <table className="w-full whitespace-nowrap text-left text-sm"><thead><tr>{[t("本地时间", "Local time"),t("智能体", "Agent"),t("操作", "Action"),t("域名", "Domain"),t("结果", "Result"),t("项目", "Project"),t("工具", "Tool")].map(k => <th key={k} className="pr-4">{k}</th>)}</tr></thead>
          <tbody>{r.records.map((row,i) => <tr key={i} className="border-t"><td className="py-2 pr-4">{new Date(row.at).toLocaleString()}</td>
            <td className="pr-4">{row.provider}</td><td className="pr-4">{labels[row.kind]}</td><td className="pr-4">{row.domain || '—'}</td>
            <td className={row.status === 'failed' ? 'text-destructive pr-4' : 'pr-4'}>{labels[row.status]}</td><td className="pr-4">{row.project || '—'}</td><td className="font-mono text-xs">{row.tool}</td></tr>)}</tbody>
        </table>
      </Card>
    </>}
  </main>
}

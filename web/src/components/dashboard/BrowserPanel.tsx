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
  navigate: '导航', interact: '浏览器交互', fetch: '抓取', search: '搜索', open: '联网打开', find: '页内查找',
  other_web: '其他联网', success: '成功', failed: '失败', unknown: '未知',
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
      if (!resp.ok || !body.success) throw new Error(body.error || '数据读取失败')
      return body.data as Report
    },
    retry: false, refetchOnWindowFocus: false,
  })
  const trend = Object.entries(r?.days ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([day, v]) => ({ day, ...v }))
  const hosts = Object.entries(r?.domains ?? {}).filter(([, v]) => v.navigate > 0).sort((a, b) => b[1].navigate - a[1].navigate).slice(0, 8)
  return <main className="mt-6 space-y-5">
    <header>
      <h2 className="font-serif text-2xl font-bold">AI 浏览器活动</h2>
      <p className="mt-1 text-sm text-muted-foreground">仅统计智能体日志。导航包含失败和未知结果，点击、截图、联网搜索与抓取单独计数。</p>
    </header>
    <form key={JSON.stringify(filter)} className="flex flex-wrap gap-2" onSubmit={e => {
      e.preventDefault()
      const fields = new FormData(e.currentTarget)
      setFilter({ domain: String(fields.get('domain')).trim(), project: String(fields.get('project')).trim() })
    }}>
      <select aria-label="智能体" className={inputClass} value={provider} onChange={e => setProvider(e.target.value)}>
        <option value="all">全部智能体</option><option value="codex">Codex</option><option value="claude">Claude Code</option><option value="dsh">DSH</option>
      </select>
      <input aria-label="域名" className={inputClass} name="domain" defaultValue={filter.domain} placeholder="域名及其子域名" />
      <input aria-label="项目" className={inputClass} name="project" defaultValue={filter.project} placeholder="项目目录名" />
      <Button type="submit">筛选</Button>
      <Button type="button" variant="ghost" onClick={() => { setFilter({ domain: '', project: '' }); setProvider('all') }}>清除</Button>
      <Button type="button" variant="outline" disabled={isFetching} onClick={() => refetch()}>刷新</Button>
    </form>
    {isPending && <p role="status">正在读取智能体日志，首次建立索引可能需要几分钟。</p>}
    {isError && <p role="alert" className="text-destructive">读取失败，请检查日志目录或稍后重试。</p>}
    {r && <>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <KpiCard label="导航尝试" value={r.navigate} /><KpiCard label="已确认成功" value={r.navigation_success} />
        <KpiCard label="独立页面" value={r.unique_pages} /><KpiCard label="浏览器交互" value={r.interact} />
      </div>
      <p className="text-sm text-muted-foreground">导航失败 {r.navigation_failed} · 结果未知 {r.navigation_unknown} · 可识别域名 {r.unique_domains} · 重复导航 {r.repeat_navigations} · 无可识别网址 {r.without_domain}。页面按去除参数与片段的地址去重。</p>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card className="min-w-0 p-5"><h3 className="mb-4 font-semibold">每日导航 · 有活动的日期</h3>
          {r.navigate ? <ResponsiveContainer width="100%" height={220}>
            <BarChart data={trend}><CartesianGrid vertical={false} strokeDasharray="3 5" opacity={0.35}/>
              <XAxis dataKey="day" tickFormatter={v => String(v).slice(5)} fontSize={11} minTickGap={20}/>
              <YAxis allowDecimals={false} width={36} fontSize={11}/><Tooltip contentStyle={{background:'var(--background)', color:'var(--foreground)'}}/>
              <Bar dataKey="navigation_success" name="成功" stackId="n" fill="#0d9488"/>
              <Bar dataKey="navigation_failed" name="失败" stackId="n" fill="#e16a56"/>
              <Bar dataKey="navigation_unknown" name="未知" stackId="n" fill="#94a3b8"/>
            </BarChart>
          </ResponsiveContainer> : <p>本范围没有导航记录</p>}
        </Card>
        <Card className="p-5"><h3 className="mb-3 font-semibold">导航域名排行</h3>
          {!hosts.length && <p>没有可识别的导航域名</p>}
          {hosts.map(([host, v]) => <button key={host} className="flex w-full items-center gap-3 py-1 text-left text-sm hover:underline" onClick={() => setFilter({ ...filter, domain: host })}>
            <span className="w-1/2 truncate" title={host}>{host}</span>
            <span className="flex-1"><span className="block h-2 rounded bg-teal-600" style={{width: String(100*v.navigate/hosts[0][1].navigate)+'%'}}/></span>
            <span className="font-mono">{v.navigate}</span>
          </button>)}
        </Card>
      </div>
      <Card className="overflow-x-auto p-5"><h3 className="mb-3 font-semibold">各智能体的浏览与联网行为</h3>
        <table className="w-full whitespace-nowrap text-left text-sm"><thead><tr>{['渠道','导航','交互','搜索','联网打开','页内查找','网页抓取'].map(k => <th key={k} className="pr-5">{k}</th>)}</tr></thead>
          <tbody>{Object.entries(r.providers).map(([p,v]) => <tr key={p} className="border-t"><td className="py-3 pr-4">{p}</td>{[v.navigate,v.interact,v.search,v.open,v.find,v.fetch].map((n,i) => <td key={i} className="font-mono">{n}</td>)}</tr>)}</tbody>
        </table>
      </Card>
      <Card className="overflow-x-auto p-5"><h3 className="mb-3 font-semibold">活动记录 · 优先展示最近的导航，最多 100 条</h3>
        {!r.records.length && <p>当前筛选条件下没有记录</p>}
        <table className="w-full whitespace-nowrap text-left text-sm"><thead><tr>{['本地时间','智能体','操作','域名','结果','项目','工具'].map(k => <th key={k} className="pr-4">{k}</th>)}</tr></thead>
          <tbody>{r.records.map((row,i) => <tr key={i} className="border-t"><td className="py-2 pr-4">{new Date(row.at).toLocaleString()}</td>
            <td className="pr-4">{row.provider}</td><td className="pr-4">{labels[row.kind]}</td><td className="pr-4">{row.domain || '—'}</td>
            <td className={row.status === 'failed' ? 'text-destructive pr-4' : 'pr-4'}>{labels[row.status]}</td><td className="pr-4">{row.project || '—'}</td><td className="font-mono text-xs">{row.tool}</td></tr>)}</tbody>
        </table>
      </Card>
    </>}
  </main>
}

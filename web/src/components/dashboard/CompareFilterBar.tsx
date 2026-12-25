import { useFilters } from '@/hooks/useFilters'
import { useView } from '@/hooks/useView'
import type { Filters } from '@/api/types'
import { Button } from '@/components/ui/button'

const PROVIDERS: NonNullable<Filters['provider']>[] = [
  'claude',
  'codex',
  'opencode',
  'pi',
  'zcode',
  'qoder',
  'dsh',
]

const PROVIDER_LABELS: Record<string, string> = {
  claude: 'Claude Code',
  codex: 'Codex',
  opencode: 'OpenCode',
  pi: 'Pi',
  zcode: 'ZCode',
  qoder: 'Qoder',
  dsh: 'DeepSeek Harness',
}

const fieldClass =
  'h-9 min-w-[220px] flex-1 rounded-md border border-input bg-background px-3 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

const providerSelectClass =
  'h-9 w-[190px] shrink-0 rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

// 跨渠道对比页专用过滤条：固定比较全部渠道；选择渠道会回到对应单渠道总览。
export function CompareFilterBar() {
  const [filters, setFilters] = useFilters()
  const [, setView] = useView()

  return (
    <div className="flex flex-wrap items-center gap-2">
      <select
        value={filters.provider ?? ''}
        onChange={(e) => {
          const provider = e.target.value
          if (!provider) return
          setFilters({ provider: provider as Filters['provider'] })
          setView('overview')
        }}
        className={providerSelectClass}
        aria-label="切换单渠道总览"
        title="跨渠道对比固定比较全部渠道；选择渠道会回到对应总览页。"
      >
        <option value="">切换单渠道总览…</option>
        {PROVIDERS.map((provider) => (
          <option key={provider} value={provider}>
            {PROVIDER_LABELS[provider]}
          </option>
        ))}
      </select>
      <input
        type="search"
        value={filters.project ?? ''}
        onChange={(e) => setFilters({ project: e.target.value || undefined })}
        placeholder="项目路径片段，如 8bit"
        className={fieldClass}
      />
      <input
        type="search"
        value={filters.model ?? ''}
        onChange={(e) => setFilters({ model: e.target.value || undefined })}
        placeholder="模型名片段，如 GLM-5.4"
        className={fieldClass}
      />
      {(filters.project || filters.model) && (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => setFilters({ project: undefined, model: undefined })}
        >
          清空
        </Button>
      )}
      <span className="text-xs text-muted-foreground">
        跨渠道固定比较全部渠道；选择渠道会回到对应总览。
      </span>
    </div>
  )
}

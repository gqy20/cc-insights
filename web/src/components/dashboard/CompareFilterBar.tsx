import { useFilters } from '@/hooks/useFilters'
import { Button } from '@/components/ui/button'

const fieldClass =
  'h-9 min-w-[220px] flex-1 rounded-md border border-input bg-background px-3 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

// 跨渠道对比页专用过滤条：不需要 provider/tool/reason，只保留项目与模型。
export function CompareFilterBar() {
  const [filters, setFilters] = useFilters()

  return (
    <div className="flex flex-wrap items-center gap-2">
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
        固定比较全部渠道；时间范围跟随右上角 preset。
      </span>
    </div>
  )
}

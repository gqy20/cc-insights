import { t } from '@/i18n'
import { useDiagnostics } from '@/api/hooks'
import { useFilters } from '@/hooks/useFilters'
import { Skeleton } from '@/components/ui/skeleton'
import { DiagnosticCard } from './DiagnosticCard'

export function DiagnosticList() {
  const [filters] = useFilters()
  const q = useDiagnostics(filters)

  if (q.isLoading) {
    return (
      <div className="grid gap-3 md:grid-cols-2">
        {Array.from({ length: 4 }).map((_, i) => (
          <Skeleton key={i} className="h-40 rounded-lg" />
        ))}
      </div>
    )
  }

  if (q.isError) {
    return <p className="text-sm text-destructive">{t("诊断加载失败。", "Could not load recommendations.")}</p>
  }

  const recs = q.data?.recommendations ?? []
  if (recs.length === 0) {
    return <p className="text-sm text-muted-foreground">{t("该时间范围内没有诊断建议。", "No recommendations for this period.")}</p>
  }

  return (
    <div className="grid gap-3 md:grid-cols-2">
      {recs.map((f) => (
        <DiagnosticCard key={f.id} finding={f} />
      ))}
    </div>
  )
}

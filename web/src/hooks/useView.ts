import { useSyncExternalStore, useCallback } from 'react'

export type AppView = 'overview' | 'compare' | 'browser'

// 视图单源：view=compare 写入 URL query，默认 overview 不落参数。
// 与 useFilters 共享 query string，切换视图不会丢时间/项目/模型过滤。
function readViewFromURL(): AppView {
  const v = new URLSearchParams(window.location.search).get('view')
  return v === 'compare' || v === 'browser' ? v : 'overview'
}

let snapshot: AppView = readViewFromURL()
const listeners = new Set<() => void>()

function subscribe(cb: () => void) {
  listeners.add(cb)
  return () => listeners.delete(cb)
}

export function useView(): [AppView, (view: AppView) => void] {
  const view = useSyncExternalStore(subscribe, () => snapshot, () => snapshot)

  const setView = useCallback((next: AppView) => {
    snapshot = next
    const url = new URL(window.location.href)
    if (next === 'overview') url.searchParams.delete('view')
    else url.searchParams.set('view', next)
    window.history.replaceState({}, '', url)
    listeners.forEach((cb) => cb())
  }, [])

  return [view, setView]
}

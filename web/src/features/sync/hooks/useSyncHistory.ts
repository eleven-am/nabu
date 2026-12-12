import { useMemo } from 'react'
import { useNabuPages, viewOf } from '@/lib/data/hooks'
import { toSyncEntries } from '../data/mappers'

export function useSyncHistory(enabled = true) {
  const pages = useNabuPages('syncHistory', undefined, { enabled })
  const history = useMemo(() => viewOf(pages.items, (data) => (data.length === 0 ? null : { entries: toSyncEntries(data) })), [pages.items])
  return { history, hasMore: pages.hasMore, loadingMore: pages.loadingMore, loadMore: pages.loadMore }
}

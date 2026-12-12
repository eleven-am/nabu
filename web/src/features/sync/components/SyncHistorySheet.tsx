import { Sheet } from '@/ui/Sheet'
import { LoadMore } from '@/ui/LoadMore'
import { Skeleton, StateView } from '@/ui/StateView'
import { useSyncHistorySheetViewModel } from '../hooks/useSyncHistorySheetViewModel'
import { SyncHistoryList } from './SyncHistoryList'

export function SyncHistorySheet() {
  const { open, history, hasMore, loadingMore, loadMore, close } = useSyncHistorySheetViewModel()
  return (
    <Sheet title="Sync history" heading open={open} onClose={close}>
      <StateView view={history} empty="No syncs yet." skeleton={<Skeleton lines={6} />} compact>
        {({ entries }) => (
          <>
            <SyncHistoryList entries={entries} />
            <LoadMore hasMore={hasMore} loading={loadingMore} onLoad={loadMore} endLabel="That is every sync." />
          </>
        )}
      </StateView>
    </Sheet>
  )
}

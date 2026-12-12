import { useSyncHistorySheetActions, useSyncHistorySheetState } from '../state/historySheet'
import { useSyncHistory } from './useSyncHistory'

export function useSyncHistorySheetViewModel() {
  const { open } = useSyncHistorySheetState()
  const { close } = useSyncHistorySheetActions()
  const { history, hasMore, loadingMore, loadMore } = useSyncHistory(open)
  return { open, history, hasMore, loadingMore, loadMore, close }
}

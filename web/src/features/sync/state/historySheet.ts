import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'

interface SyncHistorySheetState {
  open: boolean
}

class SyncHistorySheet extends Notifier<SyncHistorySheetState> {
  follow(open: boolean) {
    if (open !== this.state.open) this.updateState({ open })
  }

  close() {
    this.follow(false)
    sheetRoute.close('syncs')
  }
}

export const syncHistorySheet = new SyncHistorySheet({ open: false })
session.scope(syncHistorySheet)
export const useSyncHistorySheetState = syncHistorySheet.createStateHook()
export const useSyncHistorySheetActions = syncHistorySheet.createActionsHook('close')

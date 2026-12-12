import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'
import { ActionSheet, idle, type ActionState } from '@/ui/state/actionSheet'
import type { Uuid } from '@/lib/contract/types'

export interface HistorySheetState extends ActionState {
  seriesId: Uuid | null
  pendingVaries: boolean | null
}

const closed: HistorySheetState = { ...idle, seriesId: null, pendingVaries: null }

class RecurringHistorySheet extends ActionSheet<HistorySheetState> {
  follow(seriesId: Uuid | null) {
    if (seriesId !== this.state.seriesId) this.show({ ...closed, seriesId })
  }

  open(seriesId: Uuid) {
    this.follow(seriesId)
    sheetRoute.open('recurring', seriesId)
  }

  replaceWith(seriesId: Uuid) {
    this.follow(seriesId)
    sheetRoute.swap('recurring', seriesId)
  }

  holdVaries(varies: boolean) {
    this.updateState({ pendingVaries: varies })
  }

  close() {
    this.follow(null)
    sheetRoute.close('recurring')
  }
}

export const recurringHistorySheet = new RecurringHistorySheet(closed)
session.scope(recurringHistorySheet)
export const useRecurringHistorySheetState = recurringHistorySheet.createStateHook()
export const useRecurringHistorySheetActions = recurringHistorySheet.createActionsHook('open', 'replaceWith', 'close', 'holdVaries', 'run')

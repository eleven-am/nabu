import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'
import { ActionSheet, idle, type ActionState } from '@/ui/state/actionSheet'
import type { IsoDate, Uuid } from '@/lib/contract/types'

export interface AddToTabState extends ActionState {
  tabId: Uuid | null
  from: IsoDate | null
  to: IsoDate | null
  picked: Uuid[]
}

const closed: AddToTabState = { ...idle, tabId: null, from: null, to: null, picked: [] }

class AddToTabSheet extends ActionSheet<AddToTabState> {
  follow(tabId: Uuid | null) {
    if (tabId !== this.state.tabId) this.show({ ...closed, tabId })
  }

  open(tabId: Uuid) {
    this.follow(tabId)
    sheetRoute.open('tab', tabId)
  }

  close() {
    this.follow(null)
    sheetRoute.close('tab')
  }

  choosePeriod(change: { from?: IsoDate; to?: IsoDate }) {
    this.updateState({ ...change, picked: [] })
  }

  toggle(eventId: Uuid) {
    const picked = this.state.picked
    this.updateState({ picked: picked.includes(eventId) ? picked.filter((id) => id !== eventId) : [...picked, eventId] })
  }
}

export const addToTabSheet = new AddToTabSheet(closed)
session.scope(addToTabSheet)
export const useAddToTabState = addToTabSheet.createStateHook()
export const useAddToTabActions = addToTabSheet.createActionsHook('open', 'close', 'choosePeriod', 'toggle', 'run')

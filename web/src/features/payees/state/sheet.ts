import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'
import { SavingSheet, idle, type ActionState } from '@/ui/state/actionSheet'

export type PayeePanel = 'none' | 'category' | 'website'

export interface PayeeSheetState extends ActionState {
  payeeKey: string | null
  panel: PayeePanel
  website: string
}

const closed: PayeeSheetState = { ...idle, payeeKey: null, panel: 'none', website: '' }

class PayeeSheet extends SavingSheet<PayeeSheetState> {
  follow(payeeKey: string | null) {
    if (payeeKey !== this.state.payeeKey) this.show({ ...closed, payeeKey })
  }

  close() {
    this.follow(null)
    sheetRoute.close('payee')
  }

  togglePanel(panel: PayeePanel, savedWebsite: string) {
    this.updateState({ panel: this.state.panel === panel ? 'none' : panel, website: panel === 'website' ? savedWebsite : this.state.website, failure: null })
  }

  editWebsite(website: string) {
    this.updateState({ website, failure: null })
  }

  protected afterSuccess() {
    this.updateState({ panel: 'none' })
  }
}

export const payeeSheet = new PayeeSheet(closed)
session.scope(payeeSheet)
export const usePayeeSheetState = payeeSheet.createStateHook()
export const usePayeeSheetActions = payeeSheet.createActionsHook('close', 'togglePanel', 'editWebsite', 'runSaying', 'submitSaying')

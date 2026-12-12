import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'
import type { Uuid } from '@/lib/contract/types'

export type BalanceSpan = '3m' | '6m' | '12m' | 'all'

export type AccountChart = 'balance' | 'flows' | 'transfers'

interface AccountSheetState {
  accountId: Uuid | null
  span: BalanceSpan
  chart: AccountChart
}

const closed: AccountSheetState = { accountId: null, span: '12m', chart: 'balance' }

class AccountSheet extends Notifier<AccountSheetState> {
  follow(accountId: Uuid | null) {
    if (accountId !== this.state.accountId) this.updateState({ ...closed, accountId })
  }

  open(accountId: Uuid) {
    this.follow(accountId)
    sheetRoute.open('account', accountId)
  }

  close() {
    this.follow(null)
    sheetRoute.close('account')
  }

  showSpan(span: BalanceSpan) {
    this.updateState({ span })
  }

  showChart(chart: AccountChart) {
    this.updateState({ chart })
  }
}

export const accountSheet = new AccountSheet(closed)
session.scope(accountSheet)
export const useAccountSheetState = accountSheet.createStateHook()
export const useAccountSheetActions = accountSheet.createActionsHook('open', 'close', 'showSpan', 'showChart')

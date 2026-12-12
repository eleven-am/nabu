import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'
import { SavingSheet, idle, type ActionState } from '@/ui/state/actionSheet'
import type { Uuid } from '@/lib/contract/types'
import type { TransactionRowView } from '../data/mappers'

export type SheetScope = 'payee' | 'event'

export type PickPurpose = 'merge' | 'samePayee'

export interface PendingPick {
  purpose: PickPurpose
  from: TransactionRowView
}

export interface MoveChoice {
  accountId: string
  alwaysForPayee: boolean
}

export interface SheetState extends ActionState {
  eventId: Uuid | null
  scope: SheetScope | null
  website: string | null
  move: MoveChoice | null
  picking: PendingPick | null
}

const closed: SheetState = { ...idle, eventId: null, scope: null, website: null, move: null, picking: null }

class TransactionSheet extends SavingSheet<SheetState> {
  follow(eventId: Uuid | null) {
    if (eventId !== this.state.eventId) this.show({ ...closed, eventId, picking: this.state.picking })
  }

  open(eventId: Uuid) {
    this.follow(eventId)
    sheetRoute.open('transaction', eventId)
  }

  close() {
    this.follow(null)
    sheetRoute.close('transaction')
  }

  setScope(scope: SheetScope) {
    this.updateState({ scope })
  }

  editWebsite(website: string | null) {
    this.updateState({ website, ...(website === null ? {} : { move: null }), failure: null })
  }

  chooseMove(move: MoveChoice | null) {
    this.updateState({ move, ...(move === null ? {} : { website: null }), failure: null })
  }

  refineMove(change: Partial<MoveChoice>) {
    const move = this.state.move
    if (move) this.updateState({ move: { ...move, ...change }, failure: null })
  }

  startPicking(purpose: PickPurpose, from: TransactionRowView) {
    this.show({ ...closed, picking: { purpose, from } })
  }

  stopPicking() {
    this.updateState({ picking: null })
  }

  protected afterSuccess() {
    this.close()
  }
}

export const transactionSheet = new TransactionSheet(closed)
session.scope(transactionSheet)
export const useTransactionSheetState = transactionSheet.createStateHook()
export const useTransactionSheetActions = transactionSheet.createActionsHook('open', 'setScope', 'editWebsite', 'chooseMove', 'refineMove', 'startPicking', 'stopPicking', 'close', 'runSaying', 'submitSaying')

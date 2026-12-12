import { useCallback, useMemo } from 'react'
import { useNabuMutation } from '@/lib/data/hooks'
import { announcer } from '@/lib/announce/announcer'
import { announceOutcome } from '@/lib/announce/outcome'
import type { TransactionRowView } from '../data/mappers'
import { useTransactionSheetActions, useTransactionSheetState, type PendingPick } from '../state/sheet'

export interface PickPrompt {
  text: string
  cancel: () => void
}

const tryAgain = 'That did not work. Try again.'

function promptText(pick: PendingPick) {
  return pick.purpose === 'merge' ? `Pick the line that is the same thing as ${pick.from.name}.` : `Pick a payment to the payee ${pick.from.name} is the same as.`
}

export function useEventChooser() {
  const picking = useTransactionSheetState((state) => state.picking)
  const { open, stopPicking } = useTransactionSheetActions()
  const merge = useNabuMutation('mergeRecords')
  const samePayee = useNabuMutation('samePayee')

  const finishPick = useCallback(
    (pick: PendingPick, row: TransactionRowView) => {
      if (pick.purpose === 'merge') {
        return announceOutcome(() => merge.mutateAsync({ recordId: pick.from.faceRecordId, otherRecordId: row.faceRecordId }), { success: `${pick.from.name} and ${row.name} are now one`, failure: tryAgain })
      }
      const { payeeKey } = pick.from
      if (payeeKey === null || row.payeeKey === null) {
        announcer.say('Pick a payment that has a payee.', 'warn')
        return Promise.resolve(true)
      }
      const sameAs = row.payeeKey
      return announceOutcome(() => samePayee.mutateAsync({ payeeKey, sameAs }), { success: `${pick.from.name} is now the same payee as ${row.name}`, failure: tryAgain })
    },
    [merge, samePayee],
  )

  const choose = useCallback(
    async (row: TransactionRowView) => {
      if (picking === null) {
        open(row.id)
        return
      }
      if (row.id === picking.from.id) {
        stopPicking()
        return
      }
      if (await finishPick(picking, row)) stopPicking()
    },
    [picking, open, stopPicking, finishPick],
  )

  const prompt = useMemo<PickPrompt | null>(() => (picking === null ? null : { text: promptText(picking), cancel: stopPicking }), [picking, stopPicking])

  return { choose, prompt, picking: merge.isPending || samePayee.isPending }
}

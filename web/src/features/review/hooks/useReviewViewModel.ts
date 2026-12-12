import { useCallback, useMemo } from 'react'
import { useNabuEveryPage, useNabuPages, viewOf } from '@/lib/data/hooks'
import { announceOutcome } from '@/lib/announce/outcome'
import { categoryOptionsOf, type CategoryOption } from '@/features/categories/catalogue'
import { toRow, type TransactionRowView } from '@/features/transactions/data/mappers'
import { useEventChooser } from '@/features/transactions/hooks/useEventChooser'
import { toReviewRows, type ReviewRowView } from '../data/mappers'
import { useReviewPickerActions, useReviewPickerState } from '../state/picker'
import { useMerchantAssignment } from '@/features/categories/hooks/useMerchantAssignment'

export function useReviewViewModel() {
  const payees = useNabuPages('uncategorisedPayees', undefined)
  const doubtful = useNabuPages('eventsToCheck', undefined)
  const categories = useNabuEveryPage('categories', undefined)
  const { assignMerchant, busy } = useMerchantAssignment()
  const { choose, prompt, picking } = useEventChooser()
  const pickerFor = useReviewPickerState((state) => state.payeeKey)
  const picker = useReviewPickerActions()

  const view = useMemo(() => viewOf(payees.items, toReviewRows), [payees.items])
  const toLook = useMemo(() => (doubtful.items.data ?? []).map(toRow), [doubtful.items.data])
  const options = useMemo(() => categoryOptionsOf(categories.data ?? [], null), [categories.data])

  const openPicker = useCallback((row: ReviewRowView) => row.payeeKey !== null && picker.toggle(row.payeeKey), [picker])

  const file = useCallback(
    async (row: ReviewRowView, category: CategoryOption) => {
      const { payeeKey } = row
      if (payeeKey === null) return
      const filed = await announceOutcome(() => assignMerchant(payeeKey, category), { success: `${row.name} filed under ${category.name}`, failure: `${row.name} could not be filed. Try again.` })
      if (filed) picker.close()
    },
    [assignMerchant, picker],
  )

  const look = useCallback((row: TransactionRowView) => void choose(row), [choose])

  return {
    view,
    hasMorePayees: payees.hasMore,
    loadingMorePayees: payees.loadingMore,
    loadMorePayees: payees.loadMore,
    toLook,
    hasMoreToLook: doubtful.hasMore,
    loadingMoreToLook: doubtful.loadingMore,
    loadMoreToLook: doubtful.loadMore,
    look,
    prompt,
    picking,
    options,
    pickerFor,
    openPicker,
    file,
    busy,
  }
}

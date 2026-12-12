import { useCallback, useMemo } from 'react'
import { useNabuMutation, useNabuPages } from '@/lib/data/hooks'
import { announceOutcome } from '@/lib/announce/outcome'
import type { Uuid } from '@/lib/contract/types'
import { filedSimilarText, toSimilarOffer } from '../data/similarOffer'
import { isRaisedIn, useSimilarOfferActions, useSimilarOfferState } from '../state/similarOffer'
import { useOfferContext } from './useOfferContext'

export function useSimilarPayeesOfferViewModel() {
  const raised = useSimilarOfferState((state) => state.proposal)
  const context = useOfferContext()
  const proposal = isRaisedIn(raised, context) ? raised : null
  const { dismiss } = useSimilarOfferActions()
  const similar = useNabuPages('similarPayees', { payeeKey: proposal?.payeeKey ?? '', categoryId: proposal?.categoryId ?? ('' as Uuid) }, { enabled: proposal !== null })
  const assign = useNabuMutation('assignCategoryToSimilarPayees')

  const offer = useMemo(() => (proposal && similar.items.data ? toSimilarOffer(similar.items.data, !similar.hasMore, proposal) : null), [proposal, similar.items.data, similar.hasMore])

  const confirm = useCallback(async () => {
    if (!proposal || !offer) return
    const filed = await announceOutcome(() => assign.mutateAsync({ payeeKey: proposal.payeeKey, categoryId: proposal.categoryId }), {
      success: (filed) => filedSimilarText(filed, proposal),
      failure: 'The similar payees could not be filed. Try again.',
    })
    if (filed) dismiss()
  }, [assign, dismiss, offer, proposal])

  return { offer, categoryName: proposal?.categoryName ?? '', busy: assign.isPending, confirm, dismiss, hasMore: similar.hasMore, loadingMore: similar.loadingMore, loadMore: similar.loadMore }
}

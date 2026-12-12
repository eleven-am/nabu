import { useCallback } from 'react'
import { useNabuMutation } from '@/lib/data/hooks'
import type { Uuid } from '@/lib/contract/types'
import { useSimilarOfferActions } from '../state/similarOffer'
import { useOfferContext } from './useOfferContext'

export function useMerchantAssignment() {
  const assign = useNabuMutation('assignCategory')
  const { propose } = useSimilarOfferActions()
  const raisedIn = useOfferContext()
  const assignMerchant = useCallback(
    async (payeeKey: string, category: { id: Uuid; name: string }) => {
      await assign.mutateAsync({ scope: { payeeKey }, categoryId: category.id })
      propose({ payeeKey, categoryId: category.id, categoryName: category.name, raisedIn })
    },
    [assign, propose, raisedIn],
  )
  return { assignMerchant, busy: assign.isPending }
}

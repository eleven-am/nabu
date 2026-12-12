import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'
import type { Uuid } from '@/lib/contract/types'

export interface OfferContext {
  username: string
  pathname: string
}

export interface SimilarOfferProposal {
  payeeKey: string
  categoryId: Uuid
  categoryName: string
  raisedIn: OfferContext
}

export function isRaisedIn(proposal: SimilarOfferProposal | null, context: OfferContext): proposal is SimilarOfferProposal {
  return proposal !== null && context.username !== '' && proposal.raisedIn.username === context.username && proposal.raisedIn.pathname === context.pathname
}

export interface SimilarOfferState {
  proposal: SimilarOfferProposal | null
}

class SimilarOffer extends Notifier<SimilarOfferState> {
  propose(proposal: SimilarOfferProposal) {
    this.state = { proposal }
  }

  dismiss() {
    this.reset()
  }

  retire(payeeKey: string) {
    if (this.state.proposal?.payeeKey === payeeKey) this.reset()
  }
}

export const similarOffer = new SimilarOffer({ proposal: null })
session.scope(similarOffer)
export const useSimilarOfferState = similarOffer.createStateHook()
export const useSimilarOfferActions = similarOffer.createActionsHook('propose', 'dismiss', 'retire')

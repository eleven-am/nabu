import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'
import type { Scope } from '@/lib/contract/types'

class ConsentChoice extends Notifier<{ scope: Scope | null; deciding: 'approve' | 'deny' | null; error: string | null }> {
  choose(scope: Scope) {
    this.updateState({ scope, error: null })
  }

  begin(decision: 'approve' | 'deny') {
    this.updateState({ deciding: decision, error: null })
  }

  fail(error: string) {
    this.updateState({ deciding: null, error })
  }
}

export const consentChoice = new ConsentChoice({ scope: null, deciding: null, error: null })
session.scope(consentChoice)
export const useConsentChoiceState = consentChoice.createStateHook()
export const useConsentChoiceActions = consentChoice.createActionsHook('choose', 'begin', 'fail')

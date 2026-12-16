import { Notifier } from '@eleven-am/notifier'
import type { SsoError } from '../data/ssoError'

export interface SsoNoticeState {
  error: SsoError | null
}

class SsoNotice extends Notifier<SsoNoticeState> {
  show(error: SsoError) {
    this.updateState({ error })
  }

  clear() {
    this.reset()
  }
}

export const ssoNotice = new SsoNotice({ error: null })
export const useSsoNoticeState = ssoNotice.createStateHook()
export const useSsoNoticeActions = ssoNotice.createActionsHook('clear')

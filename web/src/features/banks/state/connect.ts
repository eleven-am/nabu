import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'

interface ConnectState {
  open: boolean
  country: string | null
  query: string
}

class ConnectDraft extends Notifier<ConnectState> {
  follow(open: boolean) {
    if (open === this.state.open) return
    if (open) this.updateState({ open: true })
    else this.reset()
  }

  open() {
    this.follow(true)
    sheetRoute.open('connect', true)
  }

  setCountry(country: string) {
    this.updateState({ country, query: '' })
  }

  setQuery(query: string) {
    this.updateState({ query })
  }

  close() {
    this.follow(false)
    sheetRoute.close('connect')
  }
}

export const connectDraft = new ConnectDraft({ open: false, country: null, query: '' })
session.scope(connectDraft)
export const useConnectState = connectDraft.createStateHook()
export const useConnectActions = connectDraft.createActionsHook('open', 'setCountry', 'setQuery', 'close')

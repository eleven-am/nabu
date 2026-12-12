import { Notifier } from '@eleven-am/notifier'

class FilterPanel extends Notifier<{ open: boolean }> {
  toggle() {
    this.updateState({ open: !this.state.open })
  }
}

export const filterPanel = new FilterPanel({ open: false })
export const useFilterPanelState = filterPanel.createStateHook()
export const useFilterPanelActions = filterPanel.createActionsHook('toggle')

const SEARCH_WRITE_DELAY_MS = 250

type SearchWrite = (text: string) => Promise<unknown>

class SearchText extends Notifier<{ typed: string | null }> {
  private waiting: ReturnType<typeof setTimeout> | null = null

  type(text: string, write: SearchWrite) {
    this.stopWaiting()
    this.updateState({ typed: text })
    this.waiting = setTimeout(() => {
      this.waiting = null
      void write(text).then(() => this.settle(text))
    }, SEARCH_WRITE_DELAY_MS)
  }

  discard() {
    this.stopWaiting()
    if (this.state.typed !== null) this.updateState({ typed: null })
  }

  private settle(text: string) {
    if (this.waiting === null && this.state.typed === text) this.updateState({ typed: null })
  }

  private stopWaiting() {
    if (this.waiting !== null) clearTimeout(this.waiting)
    this.waiting = null
  }
}

export const searchText = new SearchText({ typed: null })
export const useSearchTextState = searchText.createStateHook()
export const useSearchTextActions = searchText.createActionsHook('type', 'discard')

import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'

class ReviewPicker extends Notifier<{ payeeKey: string | null }> {
  toggle(payeeKey: string) {
    this.updateState({ payeeKey: this.state.payeeKey === payeeKey ? null : payeeKey })
  }

  close() {
    if (this.state.payeeKey !== null) this.updateState({ payeeKey: null })
  }
}

export const reviewPicker = new ReviewPicker({ payeeKey: null })
session.scope(reviewPicker)
export const useReviewPickerState = reviewPicker.createStateHook()
export const useReviewPickerActions = reviewPicker.createActionsHook('toggle', 'close')

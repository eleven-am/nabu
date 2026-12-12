import { Notifier } from '@eleven-am/notifier'

class MobileMenu extends Notifier<{ open: boolean }> {
  toggle() {
    this.updateState({ open: !this.state.open })
  }

  close() {
    if (this.state.open) this.updateState({ open: false })
  }
}

export const mobileMenu = new MobileMenu({ open: false })
export const useMobileMenuState = mobileMenu.createStateHook()
export const useMobileMenuActions = mobileMenu.createActionsHook('toggle', 'close')

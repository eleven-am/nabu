import { Notifier } from '@eleven-am/notifier'
import { session } from '@/lib/session/session'

class AlertsPanel extends Notifier<{ open: boolean }> {
  toggle() {
    this.updateState({ open: !this.state.open })
  }

  close() {
    if (this.state.open) this.updateState({ open: false })
  }
}

export const alertsPanel = new AlertsPanel({ open: false })
session.scope(alertsPanel)
export const useAlertsPanelState = alertsPanel.createStateHook()
export const useAlertsPanelActions = alertsPanel.createActionsHook('toggle', 'close')

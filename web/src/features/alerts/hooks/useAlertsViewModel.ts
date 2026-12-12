import { useCallback, useMemo } from 'react'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { announceOutcome } from '@/lib/announce/outcome'
import type { Uuid } from '@/lib/contract/types'
import { toAlertItems } from '../data/mappers'
import { useAlertsPanelActions, useAlertsPanelState } from '../state/panel'

export function useAlertsViewModel() {
  const alerts = useNabuPages('alerts', undefined)
  const unreadCount = useNabuQuery('alertUnreadCount', undefined)
  const markRead = useNabuMutation('markAlertsRead')
  const dismiss = useNabuMutation('dismissAlert')
  const { open } = useAlertsPanelState()
  const panel = useAlertsPanelActions()

  const list = useMemo(() => viewOf(alerts.items, (data) => (data.length === 0 ? null : { items: toAlertItems(data) })), [alerts.items])
  const unread = unreadCount.data ?? 0

  const toggle = useCallback(() => {
    if (!open && unread > 0) void announceOutcome(() => markRead.mutateAsync(undefined), { success: null, failure: 'Alerts could not be marked as read' })
    panel.toggle()
  }, [open, unread, markRead, panel])

  const dismissAlert = useCallback(
    (id: Uuid) => announceOutcome(() => dismiss.mutateAsync({ alertId: id }), { success: 'Alert dismissed', failure: 'The alert could not be dismissed' }),
    [dismiss],
  )

  return { open, toggle, close: panel.close, list, hasMore: alerts.hasMore, loadingMore: alerts.loadingMore, loadMore: alerts.loadMore, unread, dismissAlert }
}

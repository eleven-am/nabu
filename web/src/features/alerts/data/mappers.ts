import type { Alert, Uuid } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'
import { formatMoney } from '@/lib/money/format'

export interface AlertItem {
  id: Uuid
  text: string
  to: '/recurring' | '/settings'
  unread: boolean
  logoUrl: string | null
}

function toItem(alert: Alert): AlertItem {
  if (alert.kind === 'invite_locked') {
    return { id: alert.id, text: `Invite for ${alert.email} cancelled after 5 wrong codes`, to: '/settings', unread: alert.unread, logoUrl: null }
  }
  return {
    id: alert.id,
    text: `${alert.name} ${formatMoney(alert.from, alert.currency)} → ${formatMoney(alert.to, alert.currency)} · since ${formatDay(alert.changedOn)}`,
    to: '/recurring',
    unread: alert.unread,
    logoUrl: alert.logoUrl,
  }
}

export function toAlertItems(alerts: Alert[]): AlertItem[] {
  return alerts.map(toItem)
}

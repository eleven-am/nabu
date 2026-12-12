import type { IsoDate, Uuid } from '@/lib/contract/types'
import { viewerZone } from '@/lib/dates/viewerZone'

export interface DocumentPeriod {
  from: IsoDate
  to: IsoDate
}

function inViewerZone(path: string, period?: DocumentPeriod) {
  const query = new URLSearchParams(period ? { from: period.from, to: period.to } : {})
  query.set('timezone', viewerZone())
  return `${path}?${query.toString()}`
}

export function allAccountsStatementUrl(period: DocumentPeriod) {
  return inViewerZone('/v1/statements/all.pdf', period)
}

export function accountStatementUrl(accountId: Uuid, period: DocumentPeriod) {
  return inViewerZone(`/v1/accounts/${accountId}/statement.pdf`, period)
}

export function receiptUrl(eventId: Uuid) {
  return inViewerZone(`/v1/transactions/${eventId}/receipt.pdf`)
}

export function tabDocumentUrl(tabId: Uuid) {
  return inViewerZone(`/v1/tabs/${tabId}.pdf`)
}

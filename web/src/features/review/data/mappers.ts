import type { DecimalString, UncategorisedPayee } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'

export interface ReviewRowView {
  payeeKey: string | null
  name: string
  logoUrl: string | null
  activity: string
  totals: { currency: string; amount: DecimalString }[]
}

function paymentsLabel(count: number) {
  return `${count} ${count === 1 ? 'payment' : 'payments'}`
}

export function toReviewRows(payees: UncategorisedPayee[]): { rows: ReviewRowView[] } | null {
  if (payees.length === 0) return null
  return {
    rows: payees.map((payee) => ({
      payeeKey: payee.payeeKey,
      name: payee.name,
      logoUrl: payee.logo?.url ?? null,
      activity: `${paymentsLabel(payee.paymentCount)} · last ${formatDay(payee.lastBookedOn, true)}`,
      totals: payee.totals.map((total) => ({ currency: total.currency, amount: total.total })),
    })),
  }
}

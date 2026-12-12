import type { SimilarPayee } from '@/lib/contract/types'

export interface SimilarOfferView {
  headline: string
  payees: { payeeKey: string; name: string; category: string | null }[]
}

function similarPayees(count: number) {
  return `${count} similar ${count === 1 ? 'payee' : 'payees'}`
}

function headlineOf(shown: number, complete: boolean, categoryName: string): string {
  if (!complete) return `Also file all similar payees under ${categoryName}?`
  return `Also file ${similarPayees(shown)} under ${categoryName}?`
}

export function filedSimilarText(filed: number, chosen: { categoryName: string }): string {
  if (filed === 0) return `No similar payees were left to file under ${chosen.categoryName}`
  return `Filed ${similarPayees(filed)} under ${chosen.categoryName}`
}

export function toSimilarOffer(similar: SimilarPayee[], complete: boolean, chosen: { categoryName: string }): SimilarOfferView | null {
  if (similar.length === 0) return null
  return {
    headline: headlineOf(similar.length, complete, chosen.categoryName),
    payees: similar.map((payee) => ({ payeeKey: payee.payeeKey, name: payee.name, category: payee.category?.name ?? null })),
  }
}

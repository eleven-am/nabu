export const amountPattern = /^\d{1,13}(\.\d{1,3})?$/

const partialAmount = /^\d{0,13}([.,]\d{0,3})?$/

export type TypedAmount = { kind: 'refused' } | { kind: 'partial' } | { kind: 'cleared' } | { kind: 'amount'; amount: string }

export function readTypedAmount(typed: string): TypedAmount {
  if (!partialAmount.test(typed)) return { kind: 'refused' }
  if (typed === '') return { kind: 'cleared' }
  const amount = typed.replace(',', '.').replace(/\.$/, '')
  return amountPattern.test(amount) ? { kind: 'amount', amount } : { kind: 'partial' }
}

import { useState } from 'react'
import { readTypedAmount } from '@/lib/money/amountEntry'

export function useAmountDraft(value: string | undefined, onCommit: (amount: string) => void) {
  const shown = value ?? ''
  const [draft, setDraft] = useState(shown)
  const [seen, setSeen] = useState(shown)
  const [sent, setSent] = useState(shown)
  if (shown !== seen) {
    setSeen(shown)
    if (shown !== sent) {
      setDraft(shown)
      setSent(shown)
    }
  }
  const type = (typed: string) => {
    const read = readTypedAmount(typed)
    if (read.kind === 'refused') return
    setDraft(typed)
    if (read.kind === 'partial') return
    const amount = read.kind === 'amount' ? read.amount : ''
    setSent(amount)
    onCommit(amount)
  }
  return { draft, type }
}

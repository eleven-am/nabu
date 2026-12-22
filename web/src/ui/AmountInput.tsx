import { TextInput } from './Field'
import { useAmountDraft } from './hooks/useAmountDraft'

interface AmountInputProps {
  label: string
  placeholder: string
  value: string | undefined
  onCommit: (amount: string) => void
  className?: string
}

export function AmountInput({ label, placeholder, value, onCommit, className }: AmountInputProps) {
  const { draft, type } = useAmountDraft(value, onCommit)
  return <TextInput inputMode="decimal" placeholder={placeholder} aria-label={label} value={draft} onChange={(event) => type(event.target.value)} className={className} />
}

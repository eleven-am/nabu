import { Button } from './Button'
import { useConfirmation } from './hooks/useConfirmation'

interface ConfirmActionProps {
  action: string
  subject: string
  question: string
  onConfirm: () => void
}

export function ConfirmAction({ action, subject, question, onConfirm }: ConfirmActionProps) {
  const confirmation = useConfirmation(onConfirm)
  if (!confirmation.asking) {
    return (
      <Button tone="text" autoFocus={confirmation.refocusTrigger} onFocus={confirmation.settle} aria-label={`${action} ${subject}`} onClick={confirmation.ask}>
        {action}
      </Button>
    )
  }
  return (
    <span role="group" aria-label={question} className="flex items-baseline gap-3" onKeyDown={confirmation.onKeyDown}>
      <span className="text-[13px] text-ink-2">{question}</span>
      <Button tone="danger" aria-label={`${action} ${subject}`} onClick={confirmation.confirm}>
        {action}
      </Button>
      <Button tone="text" onClick={confirmation.cancel} autoFocus>
        Cancel
      </Button>
    </span>
  )
}

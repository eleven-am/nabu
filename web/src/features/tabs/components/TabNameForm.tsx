import { Button } from '@/ui/Button'
import { FormError, TextInput } from '@/ui/Field'

interface TabNameFormProps {
  label: string
  value: string
  failure: string | null
  busy: boolean
  onChange: (name: string) => void
  onSubmit: () => void
  onCancel: () => void
}

export function TabNameForm({ label, value, failure, busy, onChange, onSubmit, onCancel }: TabNameFormProps) {
  return (
    <form
      aria-label={label}
      className="space-y-3"
      onSubmit={(event) => {
        event.preventDefault()
        onSubmit()
      }}
    >
      <TextInput value={value} onChange={(event) => onChange(event.target.value)} placeholder="London & Paris" aria-label="Tab name" maxLength={80} autoFocus />
      <FormError message={failure} />
      <div className="flex gap-3">
        <Button tone="line" type="submit" busy={busy} disabled={value.trim() === ''}>
          Create tab
        </Button>
        <Button tone="text" disabled={busy} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

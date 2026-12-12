import { confirmationOf } from '@/lib/password/confirmation'
import { Field, FormError, TextInput } from './Field'

interface NewPasswordFieldsProps {
  label: string
  password: string
  confirmation: string
  onPassword: (password: string) => void
  onConfirmation: (confirmation: string) => void
}

export function NewPasswordFields({ label, password, confirmation, onPassword, onConfirmation }: NewPasswordFieldsProps) {
  const { mismatch } = confirmationOf(password, confirmation)
  return (
    <>
      <Field label={label} hint="12 to 72 characters.">
        <TextInput type="password" autoComplete="new-password" value={password} onChange={(event) => onPassword(event.target.value)} />
      </Field>
      <div>
        <Field label="Confirm new password">
          <TextInput type="password" autoComplete="new-password" value={confirmation} onChange={(event) => onConfirmation(event.target.value)} aria-invalid={mismatch !== null} />
        </Field>
        <FormError message={mismatch} className="mt-1.5" />
      </div>
    </>
  )
}

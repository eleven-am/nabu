import { Field, TextInput } from '@/ui/Field'
import { Segmented } from '@/ui/Segmented'
import type { MailServerValues } from '../data/mailSettings'

type Patch = Partial<Omit<MailServerValues, 'passwordSet'>>

export function MailServerFields({ values, onChange, autoFocus }: { values: MailServerValues; onChange: (patch: Patch) => void; autoFocus?: boolean }) {
  return (
    <>
      <div className="grid grid-cols-[1fr_96px] gap-4">
        <Field label="Host">
          <TextInput value={values.host} onChange={(event) => onChange({ host: event.target.value })} placeholder="smtp.example.com" spellCheck={false} autoFocus={autoFocus} />
        </Field>
        <Field label="Port">
          <TextInput inputMode="numeric" value={values.port} onChange={(event) => /^\d{0,5}$/.test(event.target.value) && onChange({ port: event.target.value })} />
        </Field>
      </div>
      <Segmented
        label="Security"
        options={[
          { value: 'starttls', label: 'STARTTLS' },
          { value: 'tls', label: 'TLS' },
          { value: 'none', label: 'None' },
        ]}
        value={values.security}
        onChange={(security) => onChange({ security })}
      />
      <Field label="Username">
        <TextInput autoComplete="off" value={values.smtpUser} onChange={(event) => onChange({ smtpUser: event.target.value })} spellCheck={false} />
      </Field>
      <Field label="Password" hint={values.passwordSet ? 'Saved and sealed. Leave empty to keep it.' : 'Sealed before it is stored.'}>
        <TextInput type="password" autoComplete="new-password" value={values.smtpPassword} onChange={(event) => onChange({ smtpPassword: event.target.value })} />
      </Field>
      <Field label="From address">
        <TextInput type="email" value={values.fromAddress} onChange={(event) => onChange({ fromAddress: event.target.value })} placeholder="nabu@example.com" />
      </Field>
    </>
  )
}

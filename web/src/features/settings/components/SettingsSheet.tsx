import { Sheet } from '@/ui/Sheet'
import { Button } from '@/ui/Button'
import { Field, FormError, Select, TextInput } from '@/ui/Field'
import { Segmented } from '@/ui/Segmented'
import { CredentialsFields } from '@/features/configuration/components/CredentialsFields'
import { MailServerFields } from '@/features/configuration/components/MailServerFields'
import { cx } from '@/ui/cx'
import { NewPasswordFields } from '@/ui/NewPasswordFields'
import { useSettingsSheetViewModel } from '../hooks/useSettingsSheetViewModel'

export function SettingsSheet() {
  const view = useSettingsSheetViewModel()
  if (view.secret) {
    return (
      <Sheet title={view.kind === 'invite' ? 'Invite code' : 'Your new key'} open={view.open} onClose={view.close} dismissible={view.dismissible} heading>
        <p className="text-[13px] text-ink-3">Copy it now. It will not be shown again.</p>
        {view.emailed ? <p className="mt-2 text-[13px] text-ink-2">We're sending it to {view.email}.</p> : null}
        <p className="mt-5 select-all break-all rounded-xl bg-ink/[0.05] px-4 py-3 font-mono text-[13px] text-ink">{view.secret}</p>
        <div className="mt-8 flex justify-end">
          <Button tone="primary" onClick={view.close} autoFocus>
            Done
          </Button>
        </div>
      </Sheet>
    )
  }
  return (
    <Sheet title={view.title} open={view.open} onClose={view.close} dismissible={view.dismissible} heading>
      <form onSubmit={view.submit} className="space-y-7">
        {view.kind === 'category' ? (
          <>
            <Field label="Name">
              <TextInput value={view.name} onChange={(event) => view.edit({ name: event.target.value })} maxLength={60} autoFocus />
            </Field>
            <div className="grid grid-cols-7 gap-2" role="radiogroup" aria-label="Colour">
              {view.palette.map((swatch) => (
                <button
                  key={swatch.value}
                  type="button"
                  role="radio"
                  aria-checked={view.color === swatch.value}
                  aria-label={swatch.value}
                  onClick={() => view.edit({ color: swatch.value })}
                  className={cx('size-7 rounded-full transition-transform', view.color === swatch.value ? 'scale-110 ring-2 ring-ink ring-offset-2 ring-offset-surface' : 'hover:scale-105')}
                  style={{ background: swatch.swatch }}
                />
              ))}
            </div>
          </>
        ) : null}
        {view.kind === 'apiKey' ? (
          <>
            <Field label="Name">
              <TextInput value={view.name} onChange={(event) => view.edit({ name: event.target.value })} placeholder="Claude Code on my laptop" autoFocus />
            </Field>
            <Segmented label="Access" options={[{ value: 'read', label: 'Read' }, { value: 'read_write', label: 'Read and write' }]} value={view.scope} onChange={(scope) => view.edit({ scope })} />
            <Field label="Expires after">
              <Select value={view.days} onChange={(event) => view.edit({ days: event.target.value })}>
                <option value="30">30 days</option>
                <option value="90">90 days</option>
                <option value="365">1 year</option>
              </Select>
            </Field>
          </>
        ) : null}
        {view.kind === 'invite' ? (
          <>
          <Field label="Their email" hint="The invite only works for this address. If the mail server is set up, nabu emails it to them.">
            <TextInput type="email" value={view.email} onChange={(event) => view.edit({ email: event.target.value })} autoFocus />
          </Field>
          <Field label="Valid for">
            <Select value={view.days} onChange={(event) => view.edit({ days: event.target.value })}>
              <option value="1">1 day</option>
              <option value="7">7 days</option>
              <option value="30">30 days</option>
            </Select>
          </Field>
          </>
        ) : null}
        {view.kind === 'credentials' ? <CredentialsFields values={{ appId: view.appId, pemLoaded: view.pem !== '' }} onAppId={(appId) => view.edit({ appId })} onPem={(pem) => view.edit({ pem })} autoFocus /> : null}
        {view.kind === 'email' ? (
          <Field label="Email" hint="Reminders and invites from nabu come here.">
            <TextInput type="email" autoComplete="email" value={view.email} onChange={(event) => view.edit({ email: event.target.value })} autoFocus />
          </Field>
        ) : null}
        {view.kind === 'mail' ? <MailServerFields values={view} onChange={view.edit} autoFocus /> : null}
        {view.kind === 'logos' ? (
          <Field label="logo.dev secret key" hint="Only merchant names are sent to logo.dev. Logos are stored and served by nabu. The key is sealed before it is stored.">
            <TextInput type="password" autoComplete="off" value={view.logoKey} onChange={(event) => view.edit({ logoKey: event.target.value })} spellCheck={false} autoFocus />
          </Field>
        ) : null}
        {view.kind === 'descriptor' ? (
          <Field label="DescriptorAPI key" hint="Only card and direct debit descriptions and the bank's country are sent to DescriptorAPI, never transfers to people. Each payee is looked up once and its name is kept by nabu. The key is sealed before it is stored.">
            <TextInput type="password" autoComplete="off" value={view.descriptorKey} onChange={(event) => view.edit({ descriptorKey: event.target.value })} spellCheck={false} autoFocus />
          </Field>
        ) : null}
        {view.kind === 'password' ? (
          <>
            <Field label="Current password">
              <TextInput type="password" autoComplete="current-password" value={view.currentPassword} onChange={(event) => view.edit({ currentPassword: event.target.value })} autoFocus />
            </Field>
            <NewPasswordFields label="New password" password={view.newPassword} confirmation={view.confirmPassword} onPassword={(newPassword) => view.edit({ newPassword })} onConfirmation={(confirmPassword) => view.edit({ confirmPassword })} />
          </>
        ) : null}
        <FormError message={view.failure} />
        <div className="flex justify-end gap-2 pt-2">
          <Button tone="text" type="button" onClick={view.close} disabled={!view.dismissible}>
            Cancel
          </Button>
          <Button tone="primary" type="submit" disabled={!view.canSave} busy={view.busy}>
            {view.kind === 'apiKey' || view.kind === 'invite' ? 'Create' : 'Save'}
          </Button>
        </div>
      </form>
    </Sheet>
  )
}

import { Button } from '@/ui/Button'
import { Field, FormError, TextInput } from '@/ui/Field'
import { CredentialsFields } from '@/features/configuration/components/CredentialsFields'
import { MailServerFields } from '@/features/configuration/components/MailServerFields'
import { NewPasswordFields } from '@/ui/NewPasswordFields'
import { useSetupViewModel } from '../hooks/useSetupViewModel'

const copy = {
  account: { title: 'Set up nabu', lead: 'You are the first one here, so this account becomes the admin. Everyone else joins by invite.', action: 'Create admin' },
  bank: { title: 'Your Enable Banking app', lead: 'nabu reads your banks through Enable Banking. Create an application there and bring its ID and key.', action: 'Save' },
  mail: { title: 'A mail server', lead: 'Used for invites, a reminder before a bank needs reconnecting, and a Monday email listing the charges due that week. You can do this later in Settings.', action: 'Save' },
  connect: { title: 'Connect your first bank', lead: 'You will sign in at your bank. nabu only ever reads. The first sync brings in six months.', action: 'Choose a bank' },
} as const

export function SetupPage() {
  const view = useSetupViewModel()
  const text = copy[view.step]
  return (
    <div className="flex min-h-dvh flex-col px-6 pb-[max(2rem,env(safe-area-inset-bottom))] pt-[max(1.75rem,env(safe-area-inset-top))] md:px-10 md:pt-10">
      <div className="flex items-baseline justify-between">
        <p className="text-[19px] font-medium leading-none tracking-[-0.04em] text-ink">nabu</p>
        <p className="figures text-[12px] text-ink-3">
          {view.index} of {view.total}
        </p>
      </div>
      <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center py-16">
        <form key={view.step} onSubmit={view.submit} className="rise">
          <h1 className="text-[30px] font-light leading-[1.1] tracking-[-0.035em] text-ink md:text-[36px]">{text.title}</h1>
          <p className="mt-4 text-[14px] leading-relaxed text-ink-3">{text.lead}</p>

          <div className="mt-12 space-y-8">
            {view.step === 'account' ? (
              <>
                <Field label="Email">
                  <TextInput type="email" autoComplete="email" value={view.form.email} onChange={(event) => view.edit({ email: event.target.value })} autoFocus />
                </Field>
                <Field label="Username">
                  <TextInput autoComplete="username" value={view.form.username} onChange={(event) => view.edit({ username: event.target.value })} />
                </Field>
                <NewPasswordFields label="Password" password={view.form.password} confirmation={view.form.confirmation} onPassword={(password) => view.edit({ password })} onConfirmation={(confirmation) => view.edit({ confirmation })} />
              </>
            ) : null}
            {view.step === 'bank' ? <CredentialsFields values={{ appId: view.form.appId, pemLoaded: view.form.pem !== '' }} onAppId={(appId) => view.edit({ appId })} onPem={(pem) => view.edit({ pem })} autoFocus /> : null}
            {view.step === 'mail' ? <MailServerFields values={{ ...view.form, passwordSet: false }} onChange={view.edit} autoFocus /> : null}
          </div>

          <FormError message={view.form.error} className="mt-6" />

          <div className="mt-12 flex items-center justify-between gap-4">
            {view.canSkip ? (
              <Button tone="text" type="button" onClick={view.skip}>
                {view.step === 'connect' ? 'Go to nabu' : 'Later'}
              </Button>
            ) : (
              <span />
            )}
            <Button tone="primary" type="submit" disabled={!view.canSubmit} busy={view.form.busy}>
              {text.action}
            </Button>
          </div>
        </form>
      </main>
      <div className="mx-auto flex w-full max-w-md gap-1.5" aria-hidden>
        {Array.from({ length: view.total }, (_, index) => (
          <span key={index} className={`h-px flex-1 transition-colors duration-500 ${index < view.index ? 'bg-ink' : 'bg-line-strong'}`} />
        ))}
      </div>
    </div>
  )
}

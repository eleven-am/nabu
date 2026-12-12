import { Button } from '@/ui/Button'
import { TextLink } from '@/ui/TextLink'
import { Field, FormError, TextInput } from '@/ui/Field'
import { useAuthViewModel } from '../hooks/useAuthViewModel'
import { NewPasswordFields } from '@/ui/NewPasswordFields'
import { Horizon } from './Horizon'
import { LegalNote } from '@/features/legal/components/LegalNote'

export function AuthPage({ mode, redirect, invite }: { mode: 'signIn' | 'signUp'; redirect?: string; invite?: string }) {
  const view = useAuthViewModel(mode, redirect, invite)
  return (
    <div className="grain grid min-h-dvh grid-cols-1 lg:grid-cols-[1.15fr_1fr]">
      <section className="relative hidden overflow-hidden border-r border-line lg:block">
        <Horizon />
        <div className="absolute inset-x-14 bottom-14">
          <p className="font-display text-[56px] font-light leading-none tracking-[-0.05em] text-ink">nabu</p>
          <p className="mt-5 max-w-sm text-[14px] leading-relaxed text-ink-2">Every account, every currency, one quiet ledger. Your banks, read gently and kept to yourself.</p>
        </div>
      </section>
      <section className="flex items-center justify-center px-8 py-16">
        <form onSubmit={view.submit} className="rise w-full max-w-sm">
          <p className="eyebrow">{mode === 'signIn' ? 'Welcome back' : 'Join with an invite'}</p>
          <h1 className="mt-3 font-display text-[36px] font-light leading-none tracking-[-0.035em]">{mode === 'signIn' ? 'Sign in' : 'Create your account'}</h1>
          <div className="mt-12 space-y-8">
            {mode === 'signUp' ? (
              <Field label="Email" hint="The address your invite was sent to.">
                <TextInput type="email" autoComplete="email" value={view.email} onChange={(event) => view.setEmail(event.target.value)} autoFocus />
              </Field>
            ) : null}
            <Field label="Username">
              <TextInput autoComplete="username" value={view.username} onChange={(event) => view.setUsername(event.target.value)} autoFocus={mode === 'signIn'} />
            </Field>
            {mode === 'signIn' ? (
              <Field label="Password">
                <TextInput type="password" autoComplete="current-password" value={view.password} onChange={(event) => view.setPassword(event.target.value)} />
              </Field>
            ) : (
              <NewPasswordFields label="Password" password={view.password} confirmation={view.confirmation} onPassword={view.setPassword} onConfirmation={view.setConfirmation} />
            )}
            {mode === 'signUp' ? (
              <Field label="Invite code">
                <TextInput value={view.inviteCode} onChange={(event) => view.setInviteCode(event.target.value)} spellCheck={false} />
              </Field>
            ) : null}
          </div>
          {view.notice === null ? null : (
            <p role="status" className="mt-6 text-[13px] text-ink-3">
              {view.notice}
            </p>
          )}
          <FormError message={view.error} className="mt-6" />
          <div className="mt-10 flex items-center justify-between">
            {mode === 'signIn' ? (
              <TextLink to="/signup">Have an invite?</TextLink>
            ) : (
              <TextLink to="/login">I have an account</TextLink>
            )}
            <Button tone="primary" type="submit" disabled={!view.canSubmit} busy={view.busy}>
              {mode === 'signIn' ? 'Sign in' : 'Create account'}
            </Button>
          </div>
          <LegalNote className="mt-16" />
        </form>
      </section>
    </div>
  )
}

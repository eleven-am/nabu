import type { SetupStatus } from '@/lib/contract/types'
import { Button } from '@/ui/Button'
import { LegalNote } from '@/features/legal/components/LegalNote'
import { useSsoSignInViewModel } from '../hooks/useSsoSignInViewModel'
import { AuthLayout } from './AuthLayout'

export function SsoSignInPage({ setup }: { setup: SetupStatus }) {
  const view = useSsoSignInViewModel(setup)
  return (
    <AuthLayout>
      <div className="rise w-full max-w-sm">
        <p className="eyebrow">Welcome back</p>
        <h1 className="mt-3 font-display text-[36px] font-light leading-none tracking-[-0.035em]">Sign in</h1>
        {view.notice === null ? null : (
          <p role="status" className="mt-8 text-[13px] text-ink-3">
            {view.notice}
          </p>
        )}
        <div className="mt-12">
          <Button tone="primary" onClick={view.signIn} disabled={!view.canSignIn}>
            Sign in with {view.providerName}
          </Button>
        </div>
        <LegalNote className="mt-16" />
      </div>
    </AuthLayout>
  )
}

import { Button } from '@/ui/Button'
import { FormError } from '@/ui/Field'
import { Skeleton, StateView } from '@/ui/StateView'
import { SignInLink } from '@/ui/SignInLink'
import { StandalonePage } from '@/ui/StandalonePage'
import { cx } from '@/ui/cx'
import { useConsentViewModel } from '../hooks/useConsentViewModel'

export function ConsentPage() {
  const page = useConsentViewModel()
  return (
    <StandalonePage>
      <StateView view={page.view} empty={null} skeleton={<Skeleton lines={4} />}>
        {(ready) => (
          <div className="rise">
            <h1 className="text-[30px] font-light leading-[1.1] tracking-[-0.035em] text-ink md:text-[36px]">
              {ready.request.clientName} would like to see your money.
            </h1>
            <p className="mt-4 text-[13px] text-ink-3">
              It will return you to {ready.request.redirectHost}
              {ready.request.clientKind === 'dynamic' ? ' · registered just now' : ''}
            </p>

            <div className="mt-12 space-y-2" role="radiogroup" aria-label="Access">
              {[
                { value: 'read' as const, title: 'Read only', detail: 'Balances, transactions, categories and recurring charges.' },
                ...(ready.canWrite ? [{ value: 'read_write' as const, title: 'Read and act', detail: 'Also start syncs, connect banks and manage invites.' }] : []),
              ].map((option) => (
                <button
                  key={option.value}
                  type="button"
                  role="radio"
                  aria-checked={ready.scope === option.value}
                  onClick={() => page.choose(option.value)}
                  className={cx('flex w-full items-start gap-4 rounded-2xl px-4 py-4 text-left transition-colors', ready.scope === option.value ? 'bg-ink/[0.06]' : 'hover:bg-ink/[0.03]')}
                >
                  <span aria-hidden className={cx('mt-1 size-3 shrink-0 rounded-full border', ready.scope === option.value ? 'border-ink bg-ink' : 'border-ink-3')} />
                  <span>
                    <span className="block text-[14px] text-ink">{option.title}</span>
                    <span className="mt-0.5 block text-[12.5px] leading-relaxed text-ink-3">{option.detail}</span>
                  </span>
                </button>
              ))}
            </div>

            <FormError message={page.error} className="mt-6" />

            <div className="mt-12 flex items-center justify-between gap-4">
              <Button tone="text" onClick={page.deny} busy={page.deciding === 'deny'} disabled={page.deciding !== null}>
                Deny
              </Button>
              {page.signedIn ? (
                <Button tone="primary" onClick={page.approve} busy={page.deciding === 'approve'} disabled={page.deciding !== null}>
                  Allow as {page.username}
                </Button>
              ) : (
                <SignInLink href={page.signInHref}>Sign in to allow</SignInLink>
              )}
            </div>
            <p className="mt-10 text-[12px] leading-relaxed text-ink-3">You can disconnect it any time in Settings.</p>
          </div>
        )}
      </StateView>
    </StandalonePage>
  )
}

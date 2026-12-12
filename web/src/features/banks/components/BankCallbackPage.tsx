import { Button } from '@/ui/Button'
import { FormError } from '@/ui/Field'
import { SignInLink } from '@/ui/SignInLink'
import { StandalonePage } from '@/ui/StandalonePage'
import { TextLink } from '@/ui/TextLink'
import { useBankCallbackViewModel } from '../hooks/useBankCallbackViewModel'

const headingClass = 'text-[30px] font-light leading-[1.1] tracking-[-0.035em] text-ink md:text-[36px]'
const detailClass = 'mt-4 text-[14px] leading-relaxed text-ink-2'

export function BankCallbackPage() {
  const { view, finish } = useBankCallbackViewModel()
  return (
    <StandalonePage>
      <div className="rise">
        {view.stage === 'incomplete' && (
          <>
            <h1 className={headingClass}>The bank did not finish connecting.</h1>
            <p className={detailClass}>Nothing was added to nabu. Start the connection again from Accounts.</p>
            <div className="mt-12">
              <TextLink to="/accounts">Go to accounts</TextLink>
            </div>
          </>
        )}
        {view.stage === 'signedOut' && (
          <>
            <h1 className={headingClass}>Sign in to nabu in this browser to finish connecting your bank.</h1>
            <p className={detailClass}>Use the nabu account that started the connection. You will come straight back here.</p>
            <div className="mt-12">
              <SignInLink href={view.signInHref}>Sign in</SignInLink>
            </div>
          </>
        )}
        {view.stage === 'ready' && (
          <>
            <h1 className={headingClass}>Finish connecting your bank.</h1>
            <p className={detailClass}>Your bank sent you back to nabu. Its accounts will be added for {view.username}.</p>
            <FormError message={view.error} className="mt-6" />
            <div className="mt-12 flex items-center justify-between gap-4">
              <TextLink to="/accounts">Cancel</TextLink>
              <Button tone="primary" onClick={finish} busy={view.finishing} disabled={view.finishing}>
                Finish connecting
              </Button>
            </div>
          </>
        )}
        {view.stage === 'connected' && (
          <>
            <h1 className={headingClass}>Bank connected.</h1>
            <p className={detailClass}>The first sync has started. Your accounts will fill in over the next few minutes.</p>
            <div className="mt-12">
              <TextLink to="/accounts">Go to accounts</TextLink>
            </div>
          </>
        )}
      </div>
    </StandalonePage>
  )
}

import { Button } from '@/ui/Button'
import { useGateSignedOutViewModel } from '../hooks/useGateSignedOutViewModel'
import { AuthLayout } from './AuthLayout'

export function GateSignedOutPage() {
  const view = useGateSignedOutViewModel()
  return (
    <AuthLayout>
      <div className="rise w-full max-w-sm">
        <p className="eyebrow">Session ended</p>
        <h1 className="mt-3 font-display text-[36px] font-light leading-none tracking-[-0.035em]">Signed out</h1>
        <p className="mt-8 text-[13px] text-ink-3">Reload to sign in again.</p>
        <div className="mt-12">
          <Button tone="primary" onClick={view.reload}>
            Reload
          </Button>
        </div>
      </div>
    </AuthLayout>
  )
}

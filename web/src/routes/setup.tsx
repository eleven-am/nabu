import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'
import { setupSteps } from '@/features/setup/hooks/useSetupViewModel'
import { SetupPage } from '@/features/setup/components/SetupPage'

export const Route = createFileRoute('/setup')({
  validateSearch: z.object({ step: z.enum(setupSteps).default('account') }),
  beforeLoad: async ({ context, search }) => {
    const { session, setup } = await context.arrival()
    const needsAdmin = setup?.needsAdmin ?? null
    if (session.status === 'unreachable') throw redirect({ to: '/login' })
    if (search.step === 'account' && !needsAdmin) throw redirect({ to: session.status === 'signedIn' ? '/' : '/login' })
    if (search.step !== 'account' && session.status !== 'signedIn') throw redirect({ to: '/login' })
  },
  component: SetupPage,
})

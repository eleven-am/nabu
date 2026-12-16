import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'
import { SignupPage } from '@/features/auth/components/SignupPage'

export const Route = createFileRoute('/signup')({
  validateSearch: linkSearch({ invite: z.string() }),
  beforeLoad: async ({ context }) => {
    const { session, setup } = await context.arrival()
    if (setup?.needsAdmin) throw redirect({ to: '/setup' })
    if (setup !== null && setup.authMode !== 'builtin') throw redirect({ to: '/login' })
    if (session.status === 'signedIn') throw redirect({ to: '/' })
  },
  component: SignupPage,
})

import { createFileRoute, redirect } from '@tanstack/react-router'
import { linkSearch } from '@/lib/routing/search'
import { localPathParam } from '@/lib/routing/redirect'
import { reloadForGate } from '@/lib/session/gate'
import { LoginPage } from '@/features/auth/components/LoginPage'

export const Route = createFileRoute('/login')({
  validateSearch: linkSearch({ redirect: localPathParam }),
  beforeLoad: async ({ context, search }) => {
    const { session, setup, gateRefused } = await context.arrival()
    if (setup?.needsAdmin) throw redirect({ to: '/setup' })
    if (session.status === 'signedIn') throw redirect({ to: search.redirect ?? '/' })
    const gated = gateRefused || setup?.authMode === 'proxy'
    if (gated) reloadForGate()
    return { setup, gated }
  },
  component: LoginPage,
})

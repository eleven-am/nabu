import { createFileRoute, redirect } from '@tanstack/react-router'
import { linkSearch } from '@/lib/routing/search'
import { localPathParam } from '@/lib/routing/redirect'
import { LoginPage } from '@/features/auth/components/LoginPage'

export const Route = createFileRoute('/login')({
  validateSearch: linkSearch({ redirect: localPathParam }),
  beforeLoad: async ({ context, search }) => {
    const { session, needsAdmin } = await context.arrival()
    if (needsAdmin) throw redirect({ to: '/setup' })
    if (session.status === 'signedIn') throw redirect({ to: search.redirect ?? '/' })
  },
  component: LoginPage,
})

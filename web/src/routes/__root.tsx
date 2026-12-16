import { Outlet, createRootRouteWithContext, redirect } from '@tanstack/react-router'
import type { RouterContext } from '@/router'
import { linkSearch } from '@/lib/routing/search'
import { ssoErrorParam } from '@/features/auth/data/ssoError'
import { ssoNotice } from '@/features/auth/state/SsoNotice'

export const Route = createRootRouteWithContext<RouterContext>()({
  validateSearch: linkSearch({ sso_error: ssoErrorParam }),
  beforeLoad: ({ search }) => {
    if (search.sso_error === undefined) return
    ssoNotice.show(search.sso_error)
    throw redirect({ to: '.', search: (previous: Record<string, unknown>) => ({ ...previous, sso_error: undefined }), replace: true })
  },
  component: Outlet,
})

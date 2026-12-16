import { getRouteApi } from '@tanstack/react-router'
import { AuthPage } from './AuthPage'
import { GateSignedOutPage } from './GateSignedOutPage'
import { SsoSignInPage } from './SsoSignInPage'

const route = getRouteApi('/login')

export function LoginPage() {
  const search = route.useSearch()
  const { setup, gated } = route.useRouteContext()
  if (gated) return <GateSignedOutPage />
  if (setup?.authMode === 'oidc') return <SsoSignInPage setup={setup} />
  return <AuthPage mode="signIn" redirect={search.redirect} />
}

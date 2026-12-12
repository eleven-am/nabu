import { getRouteApi } from '@tanstack/react-router'
import { AuthPage } from './AuthPage'

const route = getRouteApi('/login')

export function LoginPage() {
  const search = route.useSearch()
  return <AuthPage mode="signIn" redirect={search.redirect} />
}

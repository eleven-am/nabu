import { getRouteApi } from '@tanstack/react-router'
import { AuthPage } from './AuthPage'

const route = getRouteApi('/signup')

export function SignupPage() {
  const search = route.useSearch()
  return <AuthPage mode="signUp" invite={search.invite} />
}

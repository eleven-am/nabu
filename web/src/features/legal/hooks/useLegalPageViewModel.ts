import { useSessionState } from '@/lib/session/session'

export interface LegalEntry {
  to: '/' | '/login'
  label: string
}

const openNabu: LegalEntry = { to: '/', label: 'Open nabu' }
const signIn: LegalEntry = { to: '/login', label: 'Sign in' }

export function useLegalPageViewModel(): { entry: LegalEntry } {
  const signedIn = useSessionState((state) => state.status === 'signedIn')
  return { entry: signedIn ? openNabu : signIn }
}

import { reloadForGateAgain } from '@/lib/session/gate'

export function useGateSignedOutViewModel() {
  return { reload: reloadForGateAgain }
}

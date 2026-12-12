import { useCallback, useMemo } from 'react'
import { useNabuMutation, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { announceOutcome } from '@/lib/announce/outcome'
import { useNow } from '@/lib/clock/clock'
import { readinessOf, type ViewState } from '@/ui/StateView'
import type { Uuid } from '@/lib/contract/types'
import { availabilityOf, lastSyncOf, type SyncStatusView } from '../data/mappers'

export function useSyncViewModel(bankSessionId?: Uuid) {
  const now = useNow()
  const scope = useMemo(() => ({ bankSessionId }), [bankSessionId])
  const availability = useNabuQuery('syncAvailability', scope)
  const sync = useNabuMutation('requestSync')

  const availabilityView = useMemo(
    () => viewOf(availability, (data) => ({ bankingSetUp: data.state !== 'no_credentials', availability: availabilityOf(data.state, data.availableAt), lastSyncedAt: data.lastSyncedAt })),
    [availability],
  )
  const status = useMemo<ViewState<SyncStatusView>>(() => {
    if (availabilityView.state !== 'ready') return availabilityView
    return { state: 'ready', last: lastSyncOf(availabilityView.lastSyncedAt, now), availability: availabilityView.availability, ...readinessOf([availabilityView]) }
  }, [availabilityView, now])

  const syncNow = useCallback(
    () => announceOutcome(() => sync.mutateAsync(scope), { success: scope.bankSessionId ? 'Syncing this bank' : 'Syncing your banks', failure: 'The sync could not start' }),
    [sync, scope],
  )

  return {
    now,
    status,
    syncing: sync.isPending,
    syncNow,
    bankingMissing: availabilityView.state === 'ready' && !availabilityView.bankingSetUp,
  }
}

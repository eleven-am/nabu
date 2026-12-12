import { useMemo } from 'react'
import { useNabuEveryPage, useNabuPages, viewOf } from '@/lib/data/hooks'
import { useSessionState } from '@/lib/session/session'
import { readinessOf, type ViewState } from '@/ui/StateView'
import { toAccountGapNotices, toBankGroups, type BankGroupView } from '../data/mappers'
import { useConnectActions } from '@/features/banks/state/connect'
import { useSyncViewModel } from '@/features/sync/hooks/useSyncViewModel'
import { useSyncHistory } from '@/features/sync/hooks/useSyncHistory'
import { recentSyncsOf, type RecentSyncsView } from '@/features/sync/data/mappers'
import { useBankReconnect } from '@/features/banks/hooks/useBankReconnect'

const attentionUnavailable = 'Connection warnings could not be loaded.'

type AccountsView = { banks: BankGroupView[]; notices: string[] }

export function useAccountsViewModel() {
  const sync = useSyncViewModel()
  const { history: syncs, hasMore: moreSyncPages } = useSyncHistory()
  const accounts = useNabuPages('bankAccounts', undefined)
  const attention = useNabuEveryPage('attention', undefined)
  const { reconnectTo, reconnecting } = useBankReconnect()
  const isAdmin = useSessionState((state) => state.viewer?.role === 'admin')
  const { open } = useConnectActions()
  const view = useMemo<ViewState<AccountsView>>(() => {
    const attentionView = viewOf(attention, () => ({}))
    const accountsView = viewOf(accounts.items, (held) => {
      const banks = toBankGroups(held, toAccountGapNotices(attention.data ?? []))
      const notices = attentionView.state === 'error' ? [attentionUnavailable] : []
      return banks.length === 0 ? null : { banks, notices }
    })
    return accountsView.state === 'ready' ? { ...accountsView, ...readinessOf([accountsView, attentionView]) } : accountsView
  }, [accounts.items, attention])
  const recentSyncs = useMemo<ViewState<RecentSyncsView>>(
    () => (syncs.state === 'ready' ? { ...syncs, ...recentSyncsOf(syncs.entries, moreSyncPages) } : syncs),
    [syncs, moreSyncPages],
  )

  return {
    view,
    hasMoreAccounts: accounts.hasMore,
    loadingMoreAccounts: accounts.loadingMore,
    loadMoreAccounts: accounts.loadMore,
    recentSyncs,
    bankingMissing: sync.bankingMissing,
    isAdmin,
    connectBank: open,
    reconnectTo,
    reconnecting,
  }
}

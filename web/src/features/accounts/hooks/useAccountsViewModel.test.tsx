import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { BankSession, HeldAccount, IsoDateTime, Uuid } from '@/lib/contract/types'
import { DataError } from '@/lib/golem/failures'
import { useAccountsViewModel } from './useAccountsViewModel'

const loaded = (data: unknown) => ({ isPending: false, isError: false, error: null, data })
const failed = (error: Error) => ({ isPending: false, isError: true, error, data: undefined })

const reads = vi.hoisted(() => ({ results: {} as Record<string, unknown>, hasMore: false }))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuPages: (name: string) => ({ items: reads.results[name], hasMore: reads.hasMore, loadingMore: false, loadMore: () => undefined }),
  useNabuEveryPage: (name: string) => reads.results[name],
  useNabuMutation: () => ({ isPending: false, mutateAsync: () => Promise.resolve() }),
}))
vi.mock('@/lib/session/session', () => ({ useSessionState: () => false }))
vi.mock('@/features/banks/state/connect', () => ({ useConnectActions: () => ({ open: () => undefined }) }))
vi.mock('@/features/sync/hooks/useSyncViewModel', () => ({ useSyncViewModel: () => ({ now: Date.UTC(2026, 11, 9) }) }))

const session: BankSession = {
  id: 's1' as Uuid,
  aspspName: 'Revolut',
  aspspCountry: 'FR',
  state: 'active',
  isCurrent: true,
  currentSessionId: 's1' as Uuid,
  validUntil: null,
  createdAt: null,
  bankState: 'active',
  bankValidUntil: '2027-03-01T00:00:00Z' as IsoDateTime,
  bankStateChanges: [],
}

const held: HeldAccount = { account: { id: 'a1' as Uuid, bankSessionID: 's1' as Uuid, iban: '', displayName: 'Main', ibanTail: '', currency: 'EUR', accountType: 'CACC', balanceIsFiller: false, currentBalance: null, balanceHistory: [] }, session }

describe('accounts view', () => {
  beforeEach(() => {
    reads.results = { bankAccounts: loaded([held]), attention: loaded([]), syncHistory: loaded([]) }
    reads.hasMore = false
  })

  it('shows the banks once everything has loaded', () => {
    const { result } = renderHook(() => useAccountsViewModel())
    expect(result.current.view).toMatchObject({ state: 'ready', banks: [{ name: 'Revolut' }] })
  })

  it('offers the next page of accounts instead of saying the list was cut short', () => {
    reads.hasMore = true
    const { result } = renderHook(() => useAccountsViewModel())
    expect(result.current.view).toMatchObject({ state: 'ready', notices: [] })
    expect(result.current.hasMoreAccounts).toBe(true)
  })

  it('keeps the accounts on screen and says the connection warnings are missing when only that read fails', () => {
    reads.results.attention = failed(new DataError({ kind: 'network' }))
    const { result } = renderHook(() => useAccountsViewModel())
    expect(result.current.view).toMatchObject({ state: 'ready', banks: [{ name: 'Revolut' }], notices: ['Connection warnings could not be loaded.'] })
  })

  it('keeps the accounts on screen with a notice when refreshing them fails after they loaded', () => {
    reads.results.bankAccounts = { ...failed(new DataError({ kind: 'network' })), data: [held] }
    const { result } = renderHook(() => useAccountsViewModel())
    expect(result.current.view).toMatchObject({ state: 'ready', banks: [{ name: 'Revolut' }], refreshFailure: { kind: 'network' } })
  })

  it('reports accounts that never loaded as an error', () => {
    reads.results.bankAccounts = failed(new DataError({ kind: 'network' }))
    const { result } = renderHook(() => useAccountsViewModel())
    expect(result.current.view).toEqual({ state: 'error', failure: { kind: 'network' } })
  })
})

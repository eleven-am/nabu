import { renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Uuid } from '@/lib/contract/types'
import { useTabMembershipViewModel } from './useTabMembershipViewModel'

const tabId = 'a1b2c3d4-0000-4000-8000-000000000001' as Uuid
const eventId = 'e0000000-0000-4000-8000-000000000001' as Uuid
const held = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: () => held.current,
  useNabuPages: () => ({ items: { isPending: false, isError: false, error: null, data: [{ id: tabId, name: 'Trip' }], isPlaceholderData: false }, hasMore: false, loadingMore: false, loadMore: vi.fn() }),
  useNabuMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
}))

describe('useTabMembershipViewModel', () => {
  it('waits for the tabs holding the transaction before offering to add or remove', () => {
    held.current = { isPending: true, isError: false, error: null, data: undefined, isPlaceholderData: false }

    const { result } = renderHook(() => useTabMembershipViewModel(eventId))

    expect(result.current.options.state).toBe('loading')
  })

  it('shows a failure instead of claiming the transaction is in no tab', () => {
    held.current = { isPending: false, isError: true, error: new Error('offline'), data: undefined, isPlaceholderData: false }

    const { result } = renderHook(() => useTabMembershipViewModel(eventId))

    expect(result.current.options.state).toBe('error')
  })

  it('marks the tabs that already hold the transaction', () => {
    held.current = { isPending: false, isError: false, error: null, data: [tabId], isPlaceholderData: false }

    const { result } = renderHook(() => useTabMembershipViewModel(eventId))

    expect(result.current.options).toMatchObject({ state: 'ready', tabs: [{ id: tabId, added: true }] })
  })
})

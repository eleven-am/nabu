import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Alert, DecimalString, IsoDate, Uuid } from '@/lib/contract/types'
import { session } from '@/lib/session/session'
import { withIncarnation } from '@/testing/incarnation'
import { AcknowledgingLiveSocket } from '@/testing/liveSocket'
import { alertsPanel } from '../state/panel'
import { useAlertsViewModel } from './useAlertsViewModel'

const world = vi.hoisted(() => ({ alerts: undefined as unknown, unread: 0, pending: false, marked: 0, dismissed: [] as unknown[] }))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: () => ({ data: world.unread, isPending: false, isError: false }),
  useNabuPages: () => ({ items: { data: world.alerts, isPending: world.pending, isError: false }, hasMore: false, loadingMore: false, loadMore: () => undefined }),
  useNabuMutation: (name: string) => ({
    mutateAsync: (variables: unknown) => {
      if (name === 'markAlertsRead') world.marked += 1
      else world.dismissed.push(variables)
      return Promise.resolve({})
    },
  }),
}))

const unread: Alert = { kind: 'price_increase', id: 'a1' as Uuid, name: 'Netflix', currency: 'EUR', from: '12.990' as DecimalString, to: '15.990' as DecimalString, changedOn: '2026-12-03' as IsoDate, unread: true, logoUrl: null }

describe('alerts view model', () => {
  beforeEach(() => {
    world.alerts = [unread]
    world.unread = 1
    world.pending = false
    world.marked = 0
    world.dismissed = []
    alertsPanel.close()
  })

  it('marks the alerts read when the list is opened and not when it is closed', () => {
    const { result } = renderHook(() => useAlertsViewModel())
    act(() => result.current.toggle())
    expect(result.current.open).toBe(true)
    expect(world.marked).toBe(1)
    act(() => result.current.toggle())
    expect(result.current.open).toBe(false)
    expect(world.marked).toBe(1)
  })

  it('does not mark anything read when none is unread', () => {
    world.alerts = [{ ...unread, unread: false }]
    world.unread = 0
    const { result } = renderHook(() => useAlertsViewModel())
    act(() => result.current.toggle())
    expect(world.marked).toBe(0)
  })

  it('dismisses an alert by its id', async () => {
    const { result } = renderHook(() => useAlertsViewModel())
    await act(async () => {
      await result.current.dismissAlert('a1' as Uuid)
    })
    expect(world.dismissed).toEqual([{ alertId: 'a1' }])
  })

  it('takes the unread count from the server, not from the listed alerts', () => {
    world.alerts = []
    world.unread = 54
    const { result } = renderHook(() => useAlertsViewModel())
    expect(result.current.unread).toBe(54)
  })

  it('is loading, not empty, until the alerts arrive', () => {
    world.pending = true
    const { result } = renderHook(() => useAlertsViewModel())
    expect(result.current.list.state).toBe('loading')
  })

  it('closes the list when the session ends, so the next user never finds it open', async () => {
    const send = (input: string) =>
      Promise.resolve(new URL(input, location.origin).pathname === '/v1/session' ? new Response(null, { status: 204 }) : new Response(JSON.stringify({ data: null }), { status: 200 }))
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
    try {
      const { result } = renderHook(() => useAlertsViewModel())
      act(() => result.current.toggle())
      expect(result.current.open).toBe(true)

      await act(() => session.signOut())

      expect(result.current.open).toBe(false)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

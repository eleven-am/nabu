import { act, cleanup, renderHook } from '@testing-library/react'
import type { FormEvent } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useSetupViewModel } from './useSetupViewModel'

const routing = vi.hoisted(() => ({ navigate: vi.fn(() => Promise.resolve()) }))

vi.mock('@tanstack/react-router', () => ({
  getRouteApi: () => ({ useSearch: () => ({ step: 'connect' }) }),
  useNavigate: () => routing.navigate,
}))
vi.mock('@/lib/data/hooks', () => ({ useNabuMutation: () => ({ mutateAsync: () => Promise.resolve(true), isPending: false }) }))

afterEach(() => {
  cleanup()
  routing.navigate.mockClear()
})

describe('the last setup step', () => {
  it('opens Connect over the app in the address bar instead of sending the user to Accounts first', async () => {
    const { result } = renderHook(() => useSetupViewModel())

    await act(async () => {
      result.current.submit({ preventDefault: () => undefined } as FormEvent)
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(routing.navigate).toHaveBeenCalledTimes(1)
    expect(routing.navigate).toHaveBeenCalledWith({ to: '/', search: { connectSheet: true } })
  })
})

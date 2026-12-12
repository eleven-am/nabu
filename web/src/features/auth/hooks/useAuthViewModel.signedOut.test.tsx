import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import { golem, queryClient } from '@/lib/golem/client'
import { credentialsForm } from '../state/CredentialsForm'
import { useAuthViewModel } from './useAuthViewModel'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => () => Promise.resolve() }))

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>
    <GolemProvider client={golem}>{children}</GolemProvider>
  </QueryClientProvider>
)

afterEach(() => {
  act(() => credentialsForm.clear())
  vi.unstubAllGlobals()
  queryClient.clear()
})

describe('the sign-up page without a session', () => {
  it('loads the server invite code format and formats the typed code', async () => {
    const send = vi.fn(async (_input: string, init?: RequestInit) => {
      const query = String(JSON.parse(typeof init?.body === 'string' ? init.body : '{}').query ?? '')
      const data = query.includes('inviteCodeFormat') ? { inviteCodeFormat: { alphabet: 'ABCDEFGHJKMNPQRSTUVWXYZ', length: 6, groupLength: 3 } } : {}
      return new Response(JSON.stringify({ data }), { status: 200 })
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    const { result } = renderHook(() => useAuthViewModel('signUp', undefined, undefined), { wrapper })

    await waitFor(() => expect(send).toHaveBeenCalled())
    await waitFor(() => {
      act(() => result.current.setInviteCode('k7qm2xzr'))
      expect(result.current.inviteCode).toBe('KQM-XZR')
    })
  })
})

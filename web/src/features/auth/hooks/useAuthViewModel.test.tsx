import { act, renderHook } from '@testing-library/react'
import type { FormEvent } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { announcer, type Announcement } from '@/lib/announce/announcer'
import { announceFailure } from '@/lib/announce/outcome'
import { credentialsForm } from '../state/CredentialsForm'
import { useAuthViewModel } from './useAuthViewModel'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => () => Promise.resolve() }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string) =>
    name === 'inviteCodeFormat' ? { isPending: false, isError: false, error: null, data: { alphabet: 'ABCDEFGHJKMNPQRSTUVWXYZ', length: 6, groupLength: 3 } } : { isPending: true, isError: false, error: null, data: undefined },
}))

const submitEvent = { preventDefault: () => undefined } as FormEvent

let spoken: Announcement[] = []
let stop: () => void

beforeEach(() => {
  spoken = []
  stop = announcer.on('announced', (announcement) => spoken.push(announcement))
  vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')))
})

afterEach(() => {
  stop()
  act(() => credentialsForm.clear())
  vi.unstubAllGlobals()
})

describe('sign-in failure wording', () => {
  it('says the same thing offline in the form as a toast does', async () => {
    const offline = new TypeError('Failed to fetch')
    announceFailure(offline, 'The sync could not start')
    const { result } = renderHook(() => useAuthViewModel('signIn', undefined, undefined))
    act(() => {
      result.current.setUsername('ada')
      result.current.setPassword('correct horse battery')
    })

    await act(() => result.current.submit(submitEvent))

    expect(result.current.error).toBe(spoken[0]?.text)
    expect(result.current.error).toBe('nabu could not be reached. Check your connection.')
  })
})

describe('the sign-up invite code box', () => {
  it('takes only letters of the server alphabet, so a digit never uses up a slot', () => {
    const { result } = renderHook(() => useAuthViewModel('signUp', undefined, undefined))

    act(() => result.current.setInviteCode('k7qm2xzr'))

    expect(result.current.inviteCode).toBe('KQM-XZR')
  })
})

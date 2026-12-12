import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DataError } from '@/lib/golem/failures'
import { connectDraft } from '../state/connect'
import { useConnectViewModel } from './useConnectViewModel'

const loaded = (data: unknown) => ({ isPending: false, isError: false, error: null, data })
const failed = (error: Error) => ({ isPending: false, isError: true, error, data: undefined })

const reads = vi.hoisted(() => ({ results: {} as Record<string, unknown>, asked: [] as [string, unknown][] }))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: unknown) => {
    reads.asked.push([name, variables])
    return reads.results[name]
  },
  useNabuMutation: () => ({ isPending: false, mutateAsync: () => Promise.resolve() }),
}))

describe('bank connect list', () => {
  beforeEach(() => {
    reads.results = { bankCountries: loaded([{ code: 'FR', name: 'France', default: true }]), banks: loaded([{ name: 'Revolut', country: 'FR' }]) }
    act(() => {
      connectDraft.follow(true)
      connectDraft.setCountry('FR')
    })
  })

  afterEach(() => act(() => connectDraft.follow(false)))

  it('lists the banks of the chosen country', () => {
    const { result } = renderHook(() => useConnectViewModel())
    expect(result.current.bankList).toMatchObject({ state: 'ready', banks: [{ name: 'Revolut' }] })
  })

  it('reports a failed bank list instead of saying no banks are available', () => {
    reads.results.banks = failed(new DataError({ kind: 'network' }))
    const { result } = renderHook(() => useConnectViewModel())
    expect(result.current.bankList).toEqual({ state: 'error', failure: { kind: 'network' } })
  })

  it('asks the server to search the banks of the chosen country', () => {
    act(() => connectDraft.setQuery(' revo '))
    reads.asked = []

    renderHook(() => useConnectViewModel())

    expect(reads.asked).toContainEqual(['banks', { country: 'FR', search: ' revo ' }])
  })
})

describe('bank connect country', () => {
  afterEach(() => act(() => connectDraft.follow(false)))

  it('opens on the country the server marks as the default', () => {
    reads.results = {
      bankCountries: loaded([
        { code: 'DE', name: 'Germany', default: false },
        { code: 'NL', name: 'Netherlands', default: true },
      ]),
      banks: loaded([]),
    }
    act(() => connectDraft.follow(true))

    const { result } = renderHook(() => useConnectViewModel())

    expect(result.current.country).toBe('NL')
  })
})

import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { payeeSheet } from '../state/sheet'
import { usePayeeViewModel } from './usePayeeViewModel'

const reads = vi.hoisted(() => ({ asked: [] as [string, unknown][], feedOptions: undefined as unknown }))

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => () => Promise.resolve() }))
vi.mock('@/features/categories/hooks/useMerchantAssignment', () => ({ useMerchantAssignment: () => ({ assignMerchant: () => Promise.resolve(), busy: false }) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuPages: (_name: unknown, _variables: unknown, options: unknown) => {
    reads.feedOptions = options
    return { items: { isPending: false, isError: false, error: null, data: [] }, hasMore: false, loadingMore: false, loadMore: () => undefined }
  },
  useNabuQuery: (name: string, variables: unknown) => {
    reads.asked.push([name, variables])
    return { isPending: false, isError: false, error: null, data: undefined }
  },
  useNabuEveryPage: (name: string, variables: unknown) => {
    reads.asked.push([name, variables])
    return { isPending: false, isError: false, error: null, data: undefined, isPlaceholderData: false }
  },
  useNabuMutation: () => ({ mutateAsync: () => Promise.resolve(true), isPending: false }),
}))
vi.mock('../data/payee', () => ({
  payeeViewOf: ({ payeeKey }: { payeeKey: string }) => ({
    payeeKey,
    name: payeeKey,
    logoUrl: null,
    website: `${payeeKey}.example`,
    category: { name: 'Groceries', color: 'olive' },
    categoryId: null,
    stats: null,
    series: [],
    months: [],
    aliases: [],
    ownAccount: false,
  }),
}))

afterEach(() => {
  cleanup()
  payeeSheet.follow(null)
})

describe('the payee sheet view model', () => {
  it('never lets the transactions of another payee stand in while the sheet switches payee', () => {
    payeeSheet.follow('lidl')
    renderHook(() => usePayeeViewModel('lidl'))

    expect(reads.feedOptions).toEqual({ standsInWhileUnchanged: ['payee'] })
  })

  it('starts with the panel closed and no draft when the address bar moves to another payee', () => {
    act(() => payeeSheet.follow('lidl'))
    const { result, rerender } = renderHook(({ payeeKey }) => usePayeeViewModel(payeeKey), { initialProps: { payeeKey: 'lidl' } })
    act(() => result.current.togglePanel('website'))
    act(() => result.current.editWebsite('lidl.fr'))
    expect(result.current.panel).toBe('website')
    expect(result.current.website).toBe('lidl.fr')

    act(() => payeeSheet.follow('aldi'))
    rerender({ payeeKey: 'aldi' })

    expect(result.current.panel).toBe('none')
    expect(result.current.website).toBe('')
  })

  it('asks the server for this payee alone: its profile and its series, never every series', () => {
    reads.asked = []
    renderHook(() => usePayeeViewModel('lidl'))

    expect(reads.asked).toContainEqual(['payeeProfile', { payeeKey: 'lidl' }])
    expect(reads.asked).toContainEqual(['payeeSeries', { payeeKey: 'lidl' }])
    expect(reads.asked.map(([name]) => name)).not.toContain('recurringSeries')
  })
})

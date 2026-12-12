import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Category, Uuid } from '@/lib/contract/types'
import { announcer } from '@/lib/announce/announcer'
import { similarOffer } from '../state/similarOffer'
import { useSimilarPayeesOfferViewModel } from './useSimilarPayeesOfferViewModel'

const data = vi.hoisted(() => ({ similar: undefined as unknown, hasMore: false, mutateAsync: vi.fn(), queryArguments: [] as unknown[][], mutationNames: [] as unknown[], username: 'alice', pathname: '/review' }))

vi.mock('@/lib/session/session', async (importOriginal) => ({ ...(await importOriginal<object>()), useSessionState: (select: (state: unknown) => unknown) => select({ viewer: data.username === '' ? null : { username: data.username } }) }))
vi.mock('@tanstack/react-router', () => ({ useRouterState: ({ select }: { select: (state: unknown) => unknown }) => select({ location: { pathname: data.pathname } }) }))

vi.mock('@/lib/data/hooks', () => ({
  useNabuPages: (...args: unknown[]) => {
    data.queryArguments.push(args)
    return { items: { data: data.similar }, hasMore: data.hasMore, loadingMore: false, loadMore: () => undefined }
  },
  useNabuMutation: (name: unknown) => {
    data.mutationNames.push(name)
    return { mutateAsync: data.mutateAsync, isPending: false }
  },
}))

const pets = 'c-pets' as Uuid
const dining: Category = { id: 'c-dining' as Uuid, name: 'Dining', color: 'olive', builtinKey: null }

describe('useSimilarPayeesOfferViewModel', () => {
  afterEach(() => {
    cleanup()
    similarOffer.dismiss()
  })

  beforeEach(() => {
    data.mutateAsync.mockReset()
    data.queryArguments = []
    data.mutationNames = []
    data.hasMore = false
    data.username = 'alice'
    data.pathname = '/review'
    data.similar = [
      { payeeKey: 'ps5521', name: 'PS5521', logo: null, category: null, paymentCount: 2 },
      { payeeKey: 'ps7788', name: 'PS7788', logo: null, category: dining, paymentCount: 1 },
    ]
  })

  it('offers nothing until a merchant assignment proposes it, and does not query similar payees', () => {
    const { result } = renderHook(() => useSimilarPayeesOfferViewModel())

    expect(result.current.offer).toBeNull()
    expect(data.queryArguments.at(-1)?.[2]).toEqual({ enabled: false })
  })

  it('offers the similar payees of the merchant that was just filed', () => {
    const { result } = renderHook(() => useSimilarPayeesOfferViewModel())

    act(() => similarOffer.propose({ payeeKey: 'petshop', categoryId: pets, categoryName: 'Pets', raisedIn: { username: 'alice', pathname: '/review' } }))

    expect(data.queryArguments.at(-1)).toEqual(['similarPayees', { payeeKey: 'petshop', categoryId: pets }, { enabled: true }])
    expect(result.current.offer?.payees.map((payee) => payee.payeeKey)).toEqual(['ps5521', 'ps7788'])
  })

  it('asks the server to file every similar payee in one operation, even past the loaded page, and closes the offer', async () => {
    data.hasMore = true
    data.mutateAsync.mockResolvedValue(12)
    const say = vi.spyOn(announcer, 'say')
    const { result } = renderHook(() => useSimilarPayeesOfferViewModel())
    act(() => similarOffer.propose({ payeeKey: 'petshop', categoryId: pets, categoryName: 'Pets', raisedIn: { username: 'alice', pathname: '/review' } }))

    await act(() => result.current.confirm())

    expect(say).toHaveBeenCalledWith('Filed 12 similar payees under Pets', 'good')
    expect(data.mutationNames).toContain('assignCategoryToSimilarPayees')
    expect(data.mutateAsync).toHaveBeenCalledTimes(1)
    expect(data.mutateAsync).toHaveBeenCalledWith({ payeeKey: 'petshop', categoryId: pets })
    expect(result.current.offer).toBeNull()
  })

  it('drops the offer when the session ends', () => {
    const { result, rerender } = renderHook(() => useSimilarPayeesOfferViewModel())
    act(() => similarOffer.propose({ payeeKey: 'petshop', categoryId: pets, categoryName: 'Pets', raisedIn: { username: 'alice', pathname: '/review' } }))
    expect(result.current.offer).not.toBeNull()

    data.username = ''
    rerender()

    expect(result.current.offer).toBeNull()
  })

  it('does not show one user\'s offer to the next user', () => {
    const { result, rerender } = renderHook(() => useSimilarPayeesOfferViewModel())
    act(() => similarOffer.propose({ payeeKey: 'petshop', categoryId: pets, categoryName: 'Pets', raisedIn: { username: 'alice', pathname: '/review' } }))

    data.username = 'bob'
    rerender()

    expect(result.current.offer).toBeNull()
  })

  it('drops the offer when the user leaves the page that raised it', () => {
    const { result, rerender } = renderHook(() => useSimilarPayeesOfferViewModel())
    act(() => similarOffer.propose({ payeeKey: 'petshop', categoryId: pets, categoryName: 'Pets', raisedIn: { username: 'alice', pathname: '/review' } }))

    data.pathname = '/recurring'
    rerender()

    expect(result.current.offer).toBeNull()
  })

  it('keeps the offer open when filing fails', async () => {
    data.mutateAsync.mockRejectedValue(new Error('network'))
    const { result } = renderHook(() => useSimilarPayeesOfferViewModel())
    act(() => similarOffer.propose({ payeeKey: 'petshop', categoryId: pets, categoryName: 'Pets', raisedIn: { username: 'alice', pathname: '/review' } }))

    await act(() => result.current.confirm())

    expect(result.current.offer).not.toBeNull()
  })
})

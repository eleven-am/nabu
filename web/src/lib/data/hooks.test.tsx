import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { IsoDate } from '@/lib/contract/types'
import { TEST_INCARNATION, withIncarnation } from '@/testing/incarnation'
import { AcknowledgingLiveSocket, refusingLiveSocket } from '@/testing/liveSocket'
import { DataError, failureOf } from '@/lib/golem/failures'
import { golem, queryClient } from '@/lib/golem/client'
import { session } from '@/lib/session/session'
import { useNabuEveryPage, useNabuMutation, useNabuPages, useNabuQuery, viewOf } from './hooks'

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>
    <GolemProvider client={golem}>{children}</GolemProvider>
  </QueryClientProvider>
)

function stubServer() {
  const send = vi.fn(() => {
    const body = { data: { holdings: [], setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } } }
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
  })
  vi.stubGlobal('fetch', withIncarnation(send))
  vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
  return send
}

class CategoryEventsLiveSocket extends AcknowledgingLiveSocket {
  static readonly open = new Set<CategoryEventsLiveSocket>()
  private readonly subscriptions = new Set<string>()

  static announceCreated(id: string) {
    for (const socket of CategoryEventsLiveSocket.open) socket.announceCreated(id)
  }

  override send(raw: string) {
    const message = JSON.parse(raw) as { id?: string; type: string; payload?: { query?: string } }
    if (message.type === 'subscribe' && message.id !== undefined && message.payload?.query?.includes('categoryEvents')) {
      this.subscriptions.add(message.id)
      CategoryEventsLiveSocket.open.add(this)
    }
    if (message.type === 'complete' && message.id !== undefined) this.subscriptions.delete(message.id)
    super.send(raw)
  }

  private announceCreated(id: string) {
    if (this.readyState !== AcknowledgingLiveSocket.OPEN) return
    const frame = { categoryEvents: { version: '2', type: 'CREATED', id } }
    for (const subscription of this.subscriptions) {
      this.onmessage?.({ data: JSON.stringify({ id: subscription, type: 'next', payload: { data: frame, extensions: { golem: { dataIncarnation: TEST_INCARNATION } } } }) })
    }
  }
}

afterEach(() => {
  cleanup()
  CategoryEventsLiveSocket.open.clear()
  vi.unstubAllGlobals()
  queryClient.clear()
})

describe('useNabuQuery', () => {
  it('does not ask the server for private data while nobody is signed in', async () => {
    const send = stubServer()
    const { result } = renderHook(() => useNabuQuery('holdings', undefined), { wrapper })
    await new Promise((resolve) => setTimeout(resolve, 30))
    expect(send).not.toHaveBeenCalled()
    expect(result.current.fetchStatus).toBe('idle')
  })

  it('ends a live query the server refuses to stream in an error instead of loading forever', async () => {
    stubServer()
    vi.stubGlobal('WebSocket', refusingLiveSocket('QUERY_LIMIT_EXCEEDED', 'GraphQL query complexity 9090901 exceeds MaxComplexity (10000)'))
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useNabuQuery('holdings', undefined), { wrapper })
    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(failureOf(result.current.error)).toEqual({ kind: 'unknown' })
    await session.signOut()
  })

  it('loads private data once the session is signed in', async () => {
    stubServer()
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useNabuQuery('holdings', undefined), { wrapper })
    await waitFor(() => expect(result.current.isSuccess).toBe(true))
    await session.signOut()
  })
})

describe('useNabuQuery when its inputs change', () => {
  function stubWindows() {
    let release: () => void = () => undefined
    const later = new Promise<void>((resolve) => {
      release = resolve
    })
    const send = vi.fn(async (_input: string, init?: RequestInit) => {
      const sent = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { query?: string; variables?: { from?: string; country?: string } }
      const variables = sent.variables ?? {}
      if (variables.from === '2026-10-01' || variables.country === 'FR') await later
      const data = sent.query?.includes('flowTotals')
        ? { flowTotals: [{ bucket: null, direction: 'DBIT', total: variables.from === '2026-10-01' ? '20' : '10' }] }
        : sent.query?.includes('banks')
          ? { banks: [{ name: `${variables.country} bank`, country: variables.country }] }
          : { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }
      return new Response(JSON.stringify({ data }), { status: 200 })
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
    return { release }
  }

  const november = { by: null, currency: 'EUR', from: '2026-11-01' as IsoDate, to: '2026-11-30' as IsoDate }
  const october = { by: null, currency: 'EUR', from: '2026-10-01' as IsoDate, to: '2026-10-31' as IsoDate }

  it('keeps the previous window standing in, marked as a placeholder, until the next window arrives', async () => {
    const server = stubWindows()
    await session.signIn('leo', 'correct horse battery')
    const { result, rerender } = renderHook(({ window }) => useNabuQuery('transactionGroups', window), { wrapper, initialProps: { window: november } })
    expect(result.current.isPending).toBe(true)
    await waitFor(() => expect(result.current.data?.[0]?.sum.amount).toBe('10'))

    rerender({ window: october })
    expect(result.current.isPlaceholderData).toBe(true)
    expect(result.current.data?.[0]?.sum.amount).toBe('10')

    server.release()
    await waitFor(() => expect(result.current.data?.[0]?.sum.amount).toBe('20'))
    expect(result.current.isPlaceholderData).toBe(false)
    await session.signOut()
  })

  it('does not stand one currency in for another', async () => {
    const server = stubWindows()
    await session.signIn('leo', 'correct horse battery')
    const { result, rerender } = renderHook(({ window }) => useNabuQuery('transactionGroups', window), { wrapper, initialProps: { window: november } })
    await waitFor(() => expect(result.current.data?.[0]?.sum.amount).toBe('10'))

    rerender({ window: { ...october, currency: 'USD' } })
    expect(result.current.isPending).toBe(true)
    expect(result.current.data).toBeUndefined()

    server.release()
    await waitFor(() => expect(result.current.data?.[0]?.sum.amount).toBe('20'))
    await session.signOut()
  })

  it('does not stand one subject in for another', async () => {
    const server = stubWindows()
    await session.signIn('leo', 'correct horse battery')
    const { result, rerender } = renderHook(({ country }) => useNabuQuery('banks', { country, search: '' }), { wrapper, initialProps: { country: 'DK' } })
    await waitFor(() => expect(result.current.isSuccess).toBe(true))

    rerender({ country: 'FR' })
    expect(result.current.isPending).toBe(true)
    expect(result.current.data).toBeUndefined()

    server.release()
    await waitFor(() => expect(result.current.data?.[0]?.name).toBe('FR bank'))
    await session.signOut()
  })
})

describe('useNabuMutation', () => {
  const food = { id: 'c1', name: 'Food', color: 'olive', builtinKey: null }
  const rent = { id: 'c2', name: 'Rent', color: 'moss', builtinKey: null }

  function stubLedger() {
    let created = false
    const send = vi.fn((_input: string, init?: RequestInit) => {
      const body = String(init?.body ?? '')
      if (body.includes('createCategory')) created = true
      const data = body.includes('createCategory')
        ? { createCategory: rent }
        : body.includes('categories')
          ? { categories: created ? [food, rent] : [food] }
          : { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }
      const reply = new Response(JSON.stringify({ data }), { status: 200 })
      if (body.includes('createCategory')) setTimeout(() => CategoryEventsLiveSocket.announceCreated(rent.id), 10)
      return created ? new Promise<Response>((resolve) => setTimeout(() => resolve(reply), 50)) : Promise.resolve(reply)
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', CategoryEventsLiveSocket)
    return send
  }

  it('keeps a live query showing its data while a mutation commits, and settles on the server rows', async () => {
    stubLedger()
    await session.signIn('leo', 'correct horse battery')
    const seen: { pending: boolean; names: string[] | undefined }[] = []
    const { result } = renderHook(
      () => {
        const categories = useNabuEveryPage('categories', undefined)
        seen.push({ pending: categories.isPending, names: categories.data?.map((category) => category.name) })
        return { categories, create: useNabuMutation('createCategory') }
      },
      { wrapper },
    )
    await waitFor(() => expect(result.current.categories.data).toHaveLength(1))
    const loadedAt = seen.length
    await result.current.create.mutateAsync({ name: 'Rent', color: 'moss' })
    await waitFor(() => expect(result.current.categories.data?.map((category) => category.name)).toEqual(['Food', 'Rent']))
    expect(seen.slice(loadedAt).every((state) => !state.pending && state.names !== undefined)).toBe(true)
    await session.signOut()
  })
})

describe('useNabuMutation across sessions', () => {
  it('forgets a finished mutation when the session changes, so the next person never sees its outcome', async () => {
    stubServer()
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useNabuMutation('revokeApiKey'), { wrapper })
    await act(async () => {
      await result.current.mutateAsync({ id: 'k1' as never }).catch(() => undefined)
    })
    expect(result.current.isIdle).toBe(false)

    await act(() => session.signOut())

    await waitFor(() => expect(result.current.isIdle).toBe(true))
  })
})

describe('useNabuPages', () => {
  function stubFeed() {
    const send = vi.fn((_input: string, init?: RequestInit) => {
      const body = String(init?.body ?? '')
      const data = body.includes('mergeRecords')
        ? { mergeRecords: true }
        : body.includes('transactionFeed')
          ? { transactionFeed: { items: [], _golemNext: null } }
          : { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }
      const reply = new Response(JSON.stringify({ data }), { status: 200 })
      return body.includes('transactionFeed') ? new Promise<Response>((resolve) => setTimeout(() => resolve(reply), 50)) : Promise.resolve(reply)
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
  }

  it('keeps the transaction feed on screen after a change instead of blanking it to reload', async () => {
    stubFeed()
    await session.signIn('leo', 'correct horse battery')
    const blank: boolean[] = []
    const { result } = renderHook(
      () => {
        const feed = useNabuPages('transactions', { filter: {}, take: 5 })
        blank.push(feed.items.data === undefined)
        return { feed, merge: useNabuMutation('mergeRecords') }
      },
      { wrapper },
    )
    await waitFor(() => expect(result.current.feed.items.data).toBeDefined())
    const loadedAt = blank.length
    await result.current.merge.mutateAsync({ recordId: 'r1' as never, otherRecordId: 'r2' as never })
    await new Promise((resolve) => setTimeout(resolve, 150))
    expect(blank.slice(loadedAt).some(Boolean)).toBe(false)
    await session.signOut()
  })
})

describe('useNabuPages past the first page', () => {
  const signedIn = { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }

  function alertNumbered(index: number) {
    return { id: `a${index}`, kind: 'invite_locked', inviteEmail: `x${index}@nabu.test`, name: '', currency: null, fromAmount: null, toAmount: null, changedOn: null, readAt: null, logo: null }
  }

  function categoryNumbered(index: number) {
    return { id: `c${String(index).padStart(3, '0')}`, name: `Category ${index}`, color: 'olive', builtinKey: null }
  }

  function stubPagedLists() {
    const send = vi.fn(async (_input: string, init?: RequestInit) => {
      const sent = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { query?: string; variables?: Record<string, unknown> }
      const later = sent.variables?.['golemAfter'] !== undefined || sent.variables?.['golemCursor'] !== undefined
      const query = sent.query ?? ''
      const data = query.includes('alerts')
        ? { alerts: later ? { items: [alertNumbered(51)], _golemNext: null } : { items: Array.from({ length: 50 }, (_, index) => alertNumbered(index + 1)), _golemNext: 'second-page' } }
        : query.includes('categories')
          ? { categories: later ? [categoryNumbered(101)] : Array.from({ length: 100 }, (_, index) => categoryNumbered(index + 1)) }
          : signedIn
      return new Response(JSON.stringify({ data }), { status: 200 })
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
  }

  it('reaches the fifty-first alert when the list is scrolled to its end', async () => {
    stubPagedLists()
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useNabuPages('alerts', undefined), { wrapper })
    await waitFor(() => expect(result.current.items.data).toHaveLength(50))
    expect(result.current.hasMore).toBe(true)

    act(() => result.current.loadMore())

    await waitFor(() => expect(result.current.items.data).toHaveLength(51))
    expect(result.current.items.data?.at(-1)).toMatchObject({ id: 'a51' })
    expect(result.current.hasMore).toBe(false)
    await session.signOut()
  })

  it('reaches past a full cursor page of a generated list when it is scrolled to its end', async () => {
    stubPagedLists()
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useNabuPages('categories', undefined), { wrapper })
    await waitFor(() => expect(result.current.items.data).toHaveLength(100))
    expect(result.current.hasMore).toBe(true)

    act(() => result.current.loadMore())

    await waitFor(() => expect(result.current.items.data).toHaveLength(101))
    expect(result.current.hasMore).toBe(false)
    await session.signOut()
  })

  it('answers a lookup only once it has read every page', async () => {
    stubPagedLists()
    await session.signIn('leo', 'correct horse battery')
    const seen: (number | undefined)[] = []
    const { result } = renderHook(
      () => {
        const categories = useNabuEveryPage('categories', undefined)
        seen.push(categories.data?.length)
        return categories
      },
      { wrapper },
    )
    await waitFor(() => expect(result.current.data).toHaveLength(101))
    expect(seen.filter((length) => length !== undefined).every((length) => length === 101)).toBe(true)
    await session.signOut()
  })

  it('keeps showing the read list while it reads a page a live change added, instead of going back to loading', async () => {
    let created = false
    const send = vi.fn(async (_input: string, init?: RequestInit) => {
      const sent = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { query?: string; variables?: Record<string, unknown> }
      const later = sent.variables?.['golemAfter'] !== undefined || sent.variables?.['golemCursor'] !== undefined
      const query = sent.query ?? ''
      if (query.includes('createCategory')) {
        created = true
        setTimeout(() => CategoryEventsLiveSocket.announceCreated('c100'), 10)
      }
      const firstPage = Array.from({ length: created ? 100 : 99 }, (_, index) => categoryNumbered(index + 1))
      const data = query.includes('createCategory')
        ? { createCategory: categoryNumbered(100) }
        : query.includes('categories')
          ? { categories: later ? [] : firstPage }
          : signedIn
      return new Response(JSON.stringify({ data }), { status: 200 })
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', CategoryEventsLiveSocket)
    await session.signIn('leo', 'correct horse battery')
    const seen: { pending: boolean; length: number | undefined }[] = []
    const { result } = renderHook(
      () => {
        const categories = useNabuEveryPage('categories', undefined)
        seen.push({ pending: categories.isPending, length: categories.data?.length })
        return { categories, create: useNabuMutation('createCategory') }
      },
      { wrapper },
    )
    await waitFor(() => expect(result.current.categories.data).toHaveLength(99))
    const loadedAt = seen.length

    await result.current.create.mutateAsync({ name: 'Category 100', color: 'olive' })

    await waitFor(() => expect(result.current.categories.data).toHaveLength(100))
    expect(seen.slice(loadedAt).every((state) => !state.pending && state.length !== undefined)).toBe(true)
    await session.signOut()
  })
})

describe('useNabuPages when its filter changes', () => {
  function stubSlowSearch() {
    let release: () => void = () => undefined
    const held = new Promise<void>((resolve) => {
      release = resolve
    })
    const send = vi.fn(async (_input: string, init?: RequestInit) => {
      const sent = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { query?: string; variables?: { text?: string; payee?: string } }
      if (sent.variables?.text !== undefined || sent.variables?.payee === 'aldi') await held
      const data = sent.query?.includes('transactionFeed')
        ? { transactionFeed: { items: [], _golemNext: null } }
        : { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }
      return new Response(JSON.stringify({ data }), { status: 200 })
    })
    vi.stubGlobal('fetch', withIncarnation(send))
    vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
    return { release }
  }

  it('keeps the previous results standing in, without offering more, until the new search arrives', async () => {
    const server = stubSlowSearch()
    await session.signIn('leo', 'correct horse battery')
    const { result, rerender } = renderHook(({ filter }) => useNabuPages('transactions', { filter, take: 5 }, { standsInWhileUnchanged: [] }), { wrapper, initialProps: { filter: {} as { text?: string } } })
    await waitFor(() => expect(result.current.items.isSuccess).toBe(true))

    rerender({ filter: { text: 'lidl' } })
    expect(result.current.items.isPlaceholderData).toBe(true)
    expect(result.current.items.data).toEqual([])
    expect(result.current.hasMore).toBe(false)

    server.release()
    await waitFor(() => expect(result.current.items.isPlaceholderData).toBe(false))
    await session.signOut()
  })

  it('keeps the previous rows standing in across a payee change when every filter may stand in', async () => {
    const server = stubSlowSearch()
    await session.signIn('leo', 'correct horse battery')
    const { result, rerender } = renderHook(({ payee }) => useNabuPages('transactions', { filter: { payee }, take: 5 }, { standsInWhileUnchanged: [] }), { wrapper, initialProps: { payee: 'lidl' } })
    await waitFor(() => expect(result.current.items.isSuccess).toBe(true))

    rerender({ payee: 'aldi' })
    expect(result.current.items.isPlaceholderData).toBe(true)

    server.release()
    await waitFor(() => expect(result.current.items.isPlaceholderData).toBe(false))
    await session.signOut()
  })

  it('does not stand one payee in for another when the payee must stay the same', async () => {
    const server = stubSlowSearch()
    await session.signIn('leo', 'correct horse battery')
    const { result, rerender } = renderHook(({ payee }) => useNabuPages('transactions', { filter: { payee }, take: 5 }, { standsInWhileUnchanged: ['payee'] }), { wrapper, initialProps: { payee: 'lidl' } })
    await waitFor(() => expect(result.current.items.isSuccess).toBe(true))

    rerender({ payee: 'aldi' })
    expect(result.current.items.isPending).toBe(true)
    expect(result.current.items.data).toBeUndefined()

    server.release()
    await waitFor(() => expect(result.current.items.isSuccess).toBe(true))
    await session.signOut()
  })
})

describe('viewOf', () => {
  const offline = new DataError({ kind: 'network' })

  it('keeps data already loaded on screen and carries the failed refresh beside it', () => {
    const view = viewOf({ isPending: false, isError: true, error: offline, data: ['row'], isPlaceholderData: false }, (rows) => ({ rows }))
    expect(view).toEqual({ state: 'ready', rows: ['row'], refreshFailure: { kind: 'network' } })
  })

  it('shows the failure when nothing was loaded', () => {
    expect(viewOf({ isPending: false, isError: true, error: offline, data: undefined, isPlaceholderData: false }, (rows: string[]) => ({ rows }))).toEqual({ state: 'error', failure: { kind: 'network' } })
  })

  it('ends the session view on an unauthorized refresh even with data loaded', () => {
    const view = viewOf({ isPending: false, isError: true, error: new DataError({ kind: 'unauthorized' }), data: ['row'], isPlaceholderData: false }, (rows) => ({ rows }))
    expect(view).toEqual({ state: 'unauthorized' })
  })

  it('marks the previous result as updating while it stands in for the new inputs', () => {
    const view = viewOf({ isPending: false, isError: false, error: null, data: ['row'], isPlaceholderData: true }, (rows) => ({ rows }))
    expect(view).toEqual({ state: 'ready', rows: ['row'], updating: true })
  })

  it('does not claim the new inputs are empty while an empty previous result stands in', () => {
    const view = viewOf({ isPending: false, isError: false, error: null, data: [] as string[], isPlaceholderData: true }, (rows) => (rows.length === 0 ? null : { rows }))
    expect(view).toEqual({ state: 'loading' })
  })
})

import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Category, DecimalString, IsoDate, LedgerEvent, RecurringSeries, Uuid } from '@/lib/contract/types'
import { DataError } from '@/lib/golem/failures'
import { formatMoney } from '@/lib/money/format'
import { similarOffer, useSimilarOfferState } from '@/features/categories/state/similarOffer'
import { announcer } from '@/lib/announce/announcer'
import { getSnapshot } from '@eleven-am/notifier'
import { ledgerEvent, mainAccount, savingsAccount } from '../data/events.fixture'
import { toRow } from '../data/mappers'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { transactionSheet, useTransactionSheetState } from '../state/sheet'
import { useTransactionSheetViewModel } from './useTransactionSheetViewModel'

const data = vi.hoisted(() => ({ calls: {} as Record<string, ReturnType<typeof vi.fn>>, event: null as unknown, viewedAccount: null as string | null, viewedFrom: [] as (string | null)[], own: null as unknown, ownRead: null as null | { isPending: boolean; isError: boolean; error: Error | null; data: undefined } }))

const pets: Category = { id: 'c-pets' as Uuid, name: 'Pets', color: 'sand', builtinKey: null }

vi.mock('@/lib/session/session', async (importOriginal) => ({ ...(await importOriginal<object>()), useSessionState: (select: (state: unknown) => unknown) => select({ viewer: { username: 'alice' } }) }))
vi.mock('@tanstack/react-router', () => ({ useRouterState: ({ select }: { select: (state: unknown) => unknown }) => select({ location: { pathname: '/transactions', search: data.viewedAccount === null ? {} : { account: data.viewedAccount } } }) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => {
  const options = (await import('../data/events.fixture')).accountOptions
  return {
    ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
    useNabuQuery: (name: string) => {
      if (name === 'recurringSeriesOfEvent') return data.ownRead ?? { isPending: false, isError: false, error: null, data: data.own }
      return { isPending: false, isError: false, error: null, data: [] }
    },
    useNabuEveryPage: (name: string) => ({ isPending: false, isError: false, error: null, data: name === 'categories' ? [pets] : name === 'accountOptions' ? options : [], isPlaceholderData: false }),
    useNabuPages: () => ({ items: { isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }, hasMore: false, loadingMore: false, loadMore: vi.fn() }),
    useNabuEvent: (eventId: string | null, viewedFrom: string | null) => (data.viewedFrom.push(viewedFrom), { isPending: false, isError: false, isSuccess: true, isPlaceholderData: false, error: null, data: eventId !== null ? data.event : null }),
    useNabuMutation: (name: string) => {
      data.calls[name] ??= vi.fn().mockResolvedValue(true)
      return { mutateAsync: data.calls[name], isPending: false }
    },
  }
})

const event = ledgerEvent({ payeeKey: 'petshop', payeeName: 'Pet Shop', payeeMerge: { payeeKey: 'petshopfr', name: 'Pet Shop FR', source: 'website' } })
const incomeEvent = ledgerEvent({ payeeKey: 'employer', payeeName: 'Employer', kind: 'income', direction: 'credit', doubt: 'billOrRefund' })
const row = toRow(event)

function show(shown: LedgerEvent) {
  data.event = shown
  transactionSheet.follow(shown.id)
}
const raisedIn = { username: 'alice', pathname: '/transactions' }

function render() {
  return renderHook(() => ({ sheet: useTransactionSheetViewModel(), proposal: useSimilarOfferState((state) => state.proposal), state: useTransactionSheetState() }))
}

describe('useTransactionSheetViewModel', () => {
  afterEach(() => {
    cleanup()
    transactionSheet.stopPicking()
    transactionSheet.follow(null)
    similarOffer.dismiss()
  })

  beforeEach(() => {
    for (const call of Object.values(data.calls)) call.mockReset().mockResolvedValue(true)
    data.own = null
    data.event = null
    data.viewedAccount = null
    data.viewedFrom = []
    sheetAddressInMemory()
    data.ownRead = null
  })

  it('names the payment’s receipt in the viewer zone', () => {
    const { result } = render()
    act(() => show(event))

    expect(result.current.sheet.receiptUrl).toBe(`/v1/transactions/${event.id}/receipt.pdf?timezone=${encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone)}`)
  })

  it('reports why the series of the payment could not be loaded', () => {
    data.ownRead = { isPending: false, isError: true, error: new DataError({ kind: 'network' }), data: undefined }
    const { result } = render()
    act(() => show(event))

    expect(result.current.sheet.recurring).toEqual({ state: 'error', failure: { kind: 'network' } })
  })

  it('marks this payment as recurring at the chosen cadence when the server offers it', async () => {
    const { result } = render()
    act(() => show(event))

    expect(result.current.sheet.canMarkRecurring).toBe(true)
    await act(async () => {
      await result.current.sheet.markRecurring('quarterly')
    })

    expect(data.calls.markRecurring).toHaveBeenCalledWith({ eventId: row.id, frequency: 'quarterly', pricing: null })
  })

  it('shows the series the server says the payment belongs to and offers no mark when the server offers none', () => {
    data.own = series('petshop', row.currency, { amount: '216.000' as DecimalString, pricing: 'varying' })
    const { result } = render()
    act(() => show({ ...event, recurringOffer: { canMark: false, trackSeparately: null } }))

    expect(result.current.sheet.recurring).toMatchObject({ state: 'ready', series: expect.objectContaining({ id: `petshop-${row.currency}`, priceTerms: 'amount varies', hidden: false }) })
    expect(result.current.sheet.canMarkRecurring).toBe(false)
    expect(result.current.sheet.trackablePrice).toBeNull()
  })

  it('tracks a usage charge at this price at the frequency the server offers', async () => {
    const charged = { ...event, amount: '54.00' as DecimalString, recurringOffer: { canMark: true, trackSeparately: 'yearly' as const } }
    const { result } = render()
    act(() => show(charged))

    expect(result.current.sheet.canMarkRecurring).toBe(true)
    expect(result.current.sheet.trackablePrice).toBe(formatMoney(charged.amount, charged.currency))
    await act(async () => {
      await result.current.sheet.trackAtThisPrice()
    })

    expect(data.calls.markRecurring).toHaveBeenCalledWith({ eventId: row.id, frequency: 'yearly', pricing: 'fixed' })
  })

  it('offers no price to track at when the server offers no tracking beside a series', () => {
    const { result } = render()
    act(() => show(event))

    expect(result.current.sheet.canMarkRecurring).toBe(true)
    expect(result.current.sheet.trackablePrice).toBeNull()
  })

  it('offers no recurring mark for a free purchase the server would refuse to mark', () => {
    const { result } = render()
    act(() => show({ ...event, amount: '0.00' as DecimalString, recurringOffer: { canMark: false, trackSeparately: null } }))

    expect(result.current.sheet.canMarkRecurring).toBe(false)
  })

  it('offers no recurring mark for money in, as the server says', () => {
    const { result } = render()
    act(() => show({ ...incomeEvent, recurringOffer: { canMark: false, trackSeparately: null } }))

    expect(result.current.sheet.canMarkRecurring).toBe(false)
  })

  it('files every payment of the payee and proposes the similar payees', async () => {
    const { result } = render()
    act(() => show(event))

    await act(() => result.current.sheet.assign(pets.id) as Promise<void>)

    expect(data.calls.assignCategory).toHaveBeenCalledWith({ scope: { payeeKey: 'petshop' }, categoryId: pets.id })
    expect(result.current.proposal).toEqual({ payeeKey: 'petshop', categoryId: pets.id, categoryName: 'Pets', raisedIn })
  })

  it('files just this event and retires the offer for its payee', async () => {
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.setScope('event')
      similarOffer.propose({ payeeKey: 'petshop', categoryId: pets.id, categoryName: 'Pets', raisedIn })
    })

    await act(() => result.current.sheet.assign(pets.id) as Promise<void>)

    expect(data.calls.assignCategory).toHaveBeenCalledWith({ scope: { eventId: row.id }, categoryId: pets.id })
    expect(result.current.proposal).toBeNull()
  })

  it('uncategorises only this event', async () => {
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.setScope('event')
    })

    expect(result.current.sheet.canUncategorise).toBe(true)
    await act(async () => {
      await result.current.sheet.uncategorise()
    })

    expect(data.calls.assignCategory).toHaveBeenCalledWith({ scope: { eventId: row.id }, categoryId: null })
  })

  it('does not offer to uncategorise a whole payee', () => {
    const { result } = render()
    act(() => show(event))

    expect(result.current.sheet.scope).toBe('payee')
    expect(result.current.sheet.canUncategorise).toBe(false)
  })

  it('keeps the offer when the category change fails', async () => {
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.setScope('event')
      similarOffer.propose({ payeeKey: 'petshop', categoryId: pets.id, categoryName: 'Pets', raisedIn })
    })
    data.calls.assignCategory?.mockRejectedValue(new Error('network'))

    await act(() => result.current.sheet.assign(pets.id) as Promise<void>)

    expect(result.current.proposal?.payeeKey).toBe('petshop')
  })

  it('files money in by its payee too, since payee rules file every event that is not a move', async () => {
    const { result } = render()
    act(() => show(incomeEvent))

    expect(result.current.sheet.scope).toBe('payee')
    expect(result.current.sheet.canUsePayee).toBe(true)
    await act(() => result.current.sheet.assign(pets.id) as Promise<void>)

    expect(data.calls.assignCategory).toHaveBeenCalledWith({ scope: { payeeKey: 'employer' }, categoryId: pets.id })
  })

  it('files a move per event only', () => {
    const { result } = render()
    act(() => show(ledgerEvent({ kind: 'move', moveKind: 'transfer', payeeKey: '' })))

    expect(result.current.sheet.scope).toBe('event')
    expect(result.current.sheet.canUsePayee).toBe(false)
  })

  it('reads the event as seen from the account the page is viewing and shows the server sign', () => {
    const move = ledgerEvent({ kind: 'move', moveKind: 'transfer', payeeKey: '', accountID: mainAccount, counterAccountID: savingsAccount, shownDirection: 'credit' })
    data.viewedAccount = savingsAccount
    const { result } = render()
    act(() => show(move))

    expect(data.viewedFrom.at(-1)).toBe(savingsAccount)
    expect(result.current.sheet.row?.shownDirection).toBe('credit')
  })

  it('reads the event from no account away from an account view', () => {
    const move = ledgerEvent({ kind: 'move', moveKind: 'transfer', payeeKey: '', accountID: mainAccount, counterAccountID: savingsAccount, shownDirection: null })
    const { result } = render()
    act(() => show(move))

    expect(data.viewedFrom.at(-1)).toBeNull()
    expect(result.current.sheet.row?.shownDirection).toBeNull()
  })

  it('keeps a possible duplicate separate by setting its face line apart', async () => {
    const { result } = render()
    act(() => show(event))

    await act(async () => {
      await result.current.sheet.keepSeparate()
    })

    expect(data.calls.splitRecord).toHaveBeenCalledWith({ recordId: row.faceRecordId })
  })

  it('sends each correction about the face line of the event', async () => {
    const { result } = render()
    const face = row.faceRecordId
    act(() => show(event))
    await act(async () => {
      await result.current.sheet.isRefund()
    })
    act(() => show(event))
    await act(async () => {
      await result.current.sheet.isIncome()
    })
    act(() => show(event))
    await act(async () => {
      await result.current.sheet.notAMove()
    })
    act(() => show(event))
    await act(async () => {
      await result.current.sheet.split(face)
    })
    act(() => show(event))
    await act(async () => {
      await result.current.sheet.notSamePayee()
    })

    expect(data.calls.markRefund).toHaveBeenCalledWith({ recordId: face })
    expect(data.calls.markIncome).toHaveBeenCalledWith({ recordId: face })
    expect(data.calls.markNotMove).toHaveBeenCalledWith({ recordId: face })
    expect(data.calls.splitRecord).toHaveBeenCalledWith({ recordId: face })
    expect(data.calls.notSamePayee).toHaveBeenCalledWith({ payeeKey: 'petshopfr' })
  })

  it('marks a move with the account picked and the payee rule when asked', async () => {
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.chooseMove({ accountId: 'acc-2', alwaysForPayee: true })
    })

    await act(async () => {
      await result.current.sheet.confirmMove()
    })

    expect(data.calls.markMove).toHaveBeenCalledWith({ recordId: row.faceRecordId, accountId: 'acc-2', alwaysForPayee: true })
  })

  it('marks a move without naming the account when the account is unknown', async () => {
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.chooseMove({ accountId: '', alwaysForPayee: false })
    })

    await act(async () => {
      await result.current.sheet.confirmMove()
    })

    expect(data.calls.markMove).toHaveBeenCalledWith({ recordId: row.faceRecordId, accountId: null, alwaysForPayee: false })
  })

  it('starts picking the other line to merge with, or the payee this one is the same as', () => {
    const { result } = render()
    act(() => show(event))

    act(() => result.current.sheet.mergeWith())
    expect(result.current.state.picking).toEqual({ purpose: 'merge', from: row })
    expect(result.current.state.eventId).toBeNull()

    act(() => show(event))
    act(() => result.current.sheet.samePayeeAs())
    expect(result.current.state.picking?.purpose).toBe('samePayee')
  })

  it('saves the website of the payee without touching the offer', async () => {
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.editWebsite('example.com')
      similarOffer.propose({ payeeKey: 'petshop', categoryId: pets.id, categoryName: 'Pets', raisedIn })
    })

    await act(async () => {
      await result.current.sheet.saveWebsite()
    })

    expect(data.calls.setMerchantWebsite).toHaveBeenCalledWith({ merchantKey: 'petshop', domain: 'example.com' })
    expect(result.current.proposal?.payeeKey).toBe('petshop')
  })

  it('leaves a reopened sheet alone when a save from before it was closed finishes', async () => {
    let finish: ((value: unknown) => void) | null = null
    data.calls.markRecurring = vi.fn(() => new Promise((resolve) => (finish = resolve)))
    const { result } = render()
    act(() => show(event))
    let saving: unknown
    act(() => {
      saving = result.current.sheet.markRecurring('monthly')
    })
    expect(result.current.sheet.busy).toBe(true)

    act(() => {
      transactionSheet.follow(null)
      show(event)
    })
    await act(async () => {
      finish?.(true)
      await saving
    })

    expect(result.current.sheet.open).toBe(true)
    expect(result.current.sheet.busy).toBe(false)
    expect(getSnapshot(announcer).current?.text).not.toBe(`${row.name} is now recurring`)
  })

  it('says the network failed when a save cannot reach nabu', async () => {
    data.calls.markRecurring = vi.fn().mockRejectedValue(new DataError({ kind: 'network' }))
    const { result } = render()
    act(() => show(event))

    await act(async () => {
      await result.current.sheet.markRecurring('monthly')
    })

    expect(getSnapshot(announcer).current).toMatchObject({ text: 'nabu could not be reached. Check your connection.', tone: 'warn' })
    expect(result.current.sheet.busy).toBe(false)
  })

  it('shows a failed website save inside the website form instead of only as a toast', async () => {
    data.calls.setMerchantWebsite = vi.fn().mockRejectedValue(new DataError({ kind: 'network' }))
    const spoken: string[] = []
    const stop = announcer.on('announced', (announcement) => spoken.push(announcement.text))
    const { result } = render()
    act(() => {
      show(event)
      transactionSheet.editWebsite('example.com')
    })

    await act(async () => {
      await result.current.sheet.saveWebsite()
    })
    stop()

    expect(result.current.sheet.failure).toBe('nabu could not be reached. Check your connection.')
    expect(result.current.sheet.website).toBe('example.com')
    expect(spoken).toEqual([])
  })

  it('says it is still working once a save has hung for thirty seconds', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      data.calls.markRecurring = vi.fn(() => new Promise(() => undefined))
      const { result } = render()
      act(() => show(event))
      act(() => {
        void result.current.sheet.markRecurring('monthly')
      })
      expect(result.current.sheet.stalled).toBe(false)

      await act(() => vi.advanceTimersByTimeAsync(30_000))

      expect(result.current.sheet.stalled).toBe(true)
    } finally {
      vi.useRealTimers()
    }
  })
})

function series(payeeKey: string, currency: string, overrides: Partial<RecurringSeries> = {}): RecurringSeries {
  return {
    id: `${payeeKey}-${currency}` as Uuid,
    payeeKey,
    name: payeeKey,
    currency,
    amount: '12.340' as DecimalString,
    frequency: 'monthly',
    pricing: 'fixed',
    standing: 'due',
    timing: 'upcoming',
    status: 'active',
    origin: 'detected',
    lastSeen: '2026-12-01' as IsoDate,
    occurrences: 3,
    priceChange: null,
    priceChangeRecent: false,
    nextExpected: '2027-01-01' as IsoDate,
    category: null,
    logo: null,
    ...overrides,
  }
}

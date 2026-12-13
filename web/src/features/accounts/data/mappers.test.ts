import { describe, expect, it } from 'vitest'
import type { Account, AttentionItem, BankSession, ConnectionState, DecimalString, HeldAccount, IsoDate, IsoDateTime, Uuid } from '@/lib/contract/types'
import { toAccountGapNotices, toBankGroups } from './mappers'
import { heldAccountOf } from './sheet'

const accountId = 'a1' as Uuid
function sessionOf(id: string, overrides: Partial<BankSession> = {}): BankSession {
  return { id: id as Uuid, aspspName: 'Boursorama', aspspCountry: 'FR', state: 'active', isCurrent: true, currentSessionId: id as Uuid, validUntil: null, createdAt: null, bankState: 'active', bankValidUntil: '2027-03-01T00:00:00Z' as IsoDateTime, bankStateChanges: [], ...overrides }
}

function accountOf(id: string, session: string, overrides: Partial<Account> = {}): Account {
  return { id: id as Uuid, bankSessionID: session as Uuid, iban: '', displayName: id, ibanTail: '', currency: 'EUR', accountType: 'CACC', balanceIsFiller: false, currentBalance: null, balanceHistory: [], ...overrides }
}

function current(days: number): HeldAccount {
  const history = Array.from({ length: days }, (_, day) => ({ id: null, accountID: accountId, balanceType: null, asOf: `2026-09-${String(day + 1).padStart(2, '0')}` as IsoDate, amount: String(1800 + day) as DecimalString, currency: null }))
  return { account: accountOf(accountId, 's1', { iban: 'FR76', displayName: 'Current account', balanceHistory: history, currentBalance: history.at(-1) ?? null }), session: sessionOf('s1') }
}

describe('account balance trace', () => {
  it('gives the sparkline every day of the balance history, oldest first', () => {
    const [bank] = toBankGroups([current(28)], new Map())
    const account = bank?.accounts[0]
    expect(account?.trace).toHaveLength(28)
    expect(account?.trace[0]).toBe('1800')
    expect(account?.balance).toBe('1827')
  })

  it('has no trace and no balance when the account has no history, so nothing is drawn or invented', () => {
    const account = toBankGroups([current(0)], new Map())[0]?.accounts[0]
    expect(account?.trace).toEqual([])
    expect(account?.balance).toBeNull()
    expect(account?.balanceReported).toBe(true)
  })

  it('gives an account whose bank only sends filler balances a flat trace and no balance', () => {
    const filler = current(3)
    const account = toBankGroups([{ ...filler, account: { ...filler.account, balanceIsFiller: true } }], new Map())[0]?.accounts[0]
    expect(account?.balanceReported).toBe(false)
    expect(new Set(account?.trace).size).toBe(1)
    expect(account?.trace.length).toBeGreaterThanOrEqual(2)
    expect(account?.balance).toBeNull()
  })
})

describe('bank account grouping', () => {
  it('places the accounts of every connection of a provider under one heading', () => {
    const active = sessionOf('amex-active', { aspspName: 'American Express' })
    const expired = sessionOf('amex-expired', { aspspName: 'American Express', state: 'expired', isCurrent: false, currentSessionId: 'amex-active' as Uuid })
    const banks = toBankGroups([{ account: accountOf('old-card', 'amex-expired', { displayName: 'Old card' }), session: expired }, { account: accountOf('amex-account', 'amex-active', { displayName: 'LEO MOREL' }), session: active }], new Map())

    expect(banks).toHaveLength(1)
    expect(banks[0]?.name).toBe('American Express')
    expect(banks[0]?.accounts.map((account) => account.name)).toEqual(['Old card', 'LEO MOREL'])
  })

  it('consolidates provider sessions without merging distinct currency accounts', () => {
    const eur = sessionOf('amex-eur-session', { aspspName: 'American Express' })
    const usd = sessionOf('amex-usd-session', { aspspName: 'AMERICAN EXPRESS', aspspCountry: 'fr', state: 'expired', isCurrent: false, currentSessionId: 'amex-eur-session' as Uuid })
    const banks = toBankGroups(
      [
        { account: accountOf('amex-eur', 'amex-eur-session', { displayName: 'EUR card', accountType: 'CARD' }), session: eur },
        { account: accountOf('amex-usd', 'amex-usd-session', { displayName: 'USD card', currency: 'USD', accountType: 'CARD' }), session: usd },
      ],
      new Map(),
    )

    expect(banks).toHaveLength(1)
    expect(banks[0]?.accounts.map((account) => [account.name, account.currency])).toEqual([
      ['EUR card', 'EUR'],
      ['USD card', 'USD'],
    ])
  })
})

describe('bank access', () => {
  const connection = (id: string, validUntil: string, state: ConnectionState, currentId = id, bank: Pick<BankSession, 'bankState' | 'bankValidUntil'> = { bankState: state, bankValidUntil: validUntil as IsoDateTime }): BankSession =>
    sessionOf(id, { aspspName: 'Revolut', state, isCurrent: currentId === id, currentSessionId: currentId as Uuid, validUntil: validUntil as never, ...bank })
  const held = (account: string, session: BankSession): HeldAccount => ({ account: accountOf(account, session.id as string), session })

  it('shows a bank once, with the access of the connection the server marks current', () => {
    const currentAccess = { bankState: 'active' as const, bankValidUntil: '2026-12-20T00:00:00Z' as IsoDateTime }
    const banks = toBankGroups([held('old', connection('june', '2026-06-03T00:00:00Z', 'expired', 'current', currentAccess)), held('main', connection('current', '2026-12-20T00:00:00Z', 'active'))], new Map())
    expect(banks).toHaveLength(1)
    expect(banks[0]).toMatchObject({ id: 'current', access: { validUntil: '2026-12-20T00:00:00Z', ending: false, ended: false } })
    expect(banks[0]?.accounts.map((entry) => entry.id)).toEqual(['old', 'main'])
  })

  it('asks for a reconnect when the current connection is expiring, expired or revoked', () => {
    expect(toBankGroups([held('main', connection('current', '2026-12-10T00:00:00Z', 'expiring'))], new Map())[0]?.access).toMatchObject({ ending: true, ended: false })
    expect(toBankGroups([held('main', connection('current', '2026-12-01T00:00:00Z', 'expired'))], new Map())[0]?.access).toMatchObject({ ending: false, ended: true })
    expect(toBankGroups([held('main', connection('revoked', '2027-06-01T00:00:00Z', 'revoked'))], new Map())[0]?.access).toMatchObject({ ended: true })
  })

  it('knows the bank access from an older connection even when the current one is on a page not read yet', () => {
    const banks = toBankGroups([held('main', connection('old', '2026-06-01T00:00:00Z', 'expired', 'unlisted', { bankState: 'active', bankValidUntil: '2027-01-15T00:00:00Z' as IsoDateTime }))], new Map())
    expect(banks).toMatchObject([{ id: 'unlisted', name: 'Revolut', access: { validUntil: '2027-01-15T00:00:00Z', ending: false, ended: false } }])
  })

  it('shows the day the access ends in the viewer zone, not in UTC', () => {
    const zone = process.env.TZ
    process.env.TZ = 'America/New_York'
    try {
      const banks = toBankGroups([held('main', connection('current', '2027-03-01T02:00:00Z', 'active'))], new Map())
      expect(banks[0]?.access.until).toBe('28 Feb 2027')
    } finally {
      process.env.TZ = zone
    }
  })
})

function gapItem(account: string | null, amount: string, others: number): AttentionItem {
  return {
    kind: 'balance_gap',
    at: '2026-11-20T10:00:00Z' as IsoDateTime,
    bankSession: null,
    account: account ? { id: account as Uuid, displayName: 'Current account', currency: 'EUR' } : null,
    syncRun: null,
    gap: { from: '2026-11-03' as IsoDate, amount: amount as DecimalString, currency: 'EUR', others },
  }
}

describe('account gap notices', () => {
  it('words the missing amount and date for the affected account only', () => {
    const notices = toAccountGapNotices([gapItem(accountId, '-12.30', 0)])
    expect(notices.get(accountId)).toBe('Missing about €12.30 since 3 Nov')
    expect(notices.size).toBe(1)
  })

  it('mentions the other gaps of the same account', () => {
    expect(toAccountGapNotices([gapItem(accountId, '12.30', 1)]).get(accountId)).toBe('Missing about €12.30 since 3 Nov and 1 other gap')
    expect(toAccountGapNotices([gapItem(accountId, '12.30', 3)]).get(accountId)).toBe('Missing about €12.30 since 3 Nov and 3 other gaps')
  })

  it('ignores other attention kinds, gapless items and items without an account', () => {
    const other: AttentionItem = { ...gapItem(accountId, '1', 0), kind: 'sync_failed' }
    const gapless: AttentionItem = { ...gapItem(accountId, '1', 0), gap: null }
    expect(toAccountGapNotices([other, gapless, gapItem(null, '5', 0)]).size).toBe(0)
  })

  it('attaches the notice to the matching account and leaves the others without one', () => {
    const notices = toAccountGapNotices([gapItem(accountId, '-12.30', 0)])
    const accounts = toBankGroups([current(0)], notices)[0]?.accounts
    expect(accounts?.[0]?.gapNotice).toBe('Missing about €12.30 since 3 Nov')
    expect(toBankGroups([current(0)], new Map())[0]?.accounts[0]?.gapNotice).toBeNull()
  })
})

describe('held account read', () => {
  it('maps the one account read by id straight to the account and its bank', () => {
    const held = heldAccountOf(current(0))

    expect(held?.account.id).toBe(accountId)
    expect(held?.bank).toEqual(toBankGroups([current(0)], new Map())[0])
  })

  it('has no held account when the account read carries no identity', () => {
    expect(heldAccountOf({ ...current(0), account: accountOf(accountId, 's1', { id: null }) })).toBeNull()
  })
})

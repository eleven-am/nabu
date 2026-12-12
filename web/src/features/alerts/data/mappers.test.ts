import { describe, expect, it } from 'vitest'
import type { DecimalString, InviteLockedAlert, IsoDate, PriceIncreaseAlert, Uuid } from '@/lib/contract/types'
import { toAlertItems } from './mappers'

function alert(overrides: Partial<PriceIncreaseAlert>): PriceIncreaseAlert {
  return {
    kind: 'price_increase',
    id: 'a1' as Uuid,
    name: 'Netflix',
    currency: 'EUR',
    from: '12.990' as DecimalString,
    to: '15.990' as DecimalString,
    changedOn: '2026-12-03' as IsoDate,
    unread: true,
    logoUrl: null,
    ...overrides,
  }
}

describe('alerts view', () => {
  it('words each alert with the payee, both prices and the day the price changed', () => {
    expect(toAlertItems([alert({})])[0]).toMatchObject({ id: 'a1', text: 'Netflix €12.99 → €15.99 · since 3 Dec', to: '/recurring', unread: true })
  })

  it('has nothing to show without alerts', () => {
    expect(toAlertItems([])).toEqual([])
  })

  it('keeps the logo address for the mark', () => {
    expect(toAlertItems([alert({ logoUrl: '/logos/netflix.png' })])[0]?.logoUrl).toBe('/logos/netflix.png')
  })

  it('words a locked invite with the address and sends the admin to settings', () => {
    const locked: InviteLockedAlert = { kind: 'invite_locked', id: 'a9' as Uuid, email: 'guest@example.test', unread: true }
    expect(toAlertItems([locked])[0]).toEqual({ id: 'a9', text: 'Invite for guest@example.test cancelled after 5 wrong codes', to: '/settings', unread: true, logoUrl: null })
  })
})

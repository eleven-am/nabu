import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { IsoDate, Uuid } from '@/lib/contract/types'
import { ledgerEvent } from '../data/events.fixture'
import { groupByMonth } from '../data/mappers'
import { DayGroup } from './DayGroup'

vi.mock('@/features/payees/components/PayeeLink', () => ({
  PayeeLink: ({ payeeKey, decorative, children }: { payeeKey: string; decorative?: boolean; children: unknown }) => (
    <a href={`?payee=${payeeKey}`} aria-hidden={decorative || undefined} tabIndex={decorative ? -1 : undefined}>
      {children as never}
    </a>
  ),
}))

vi.mock('@/ui/MerchantMark', () => ({ MerchantMark: () => null }))

afterEach(cleanup)

const today = '2026-12-10' as IsoDate

function dayOf(...events: ReturnType<typeof ledgerEvent>[]) {
  const [day] = groupByMonth({ events, today, totals: null }).flatMap((month) => month.days)
  if (!day) throw new Error('no day')
  return day
}

describe('a day of transactions', () => {
  it('opens the payee from the name and the transaction from the rest of the row', () => {
    const onOpen = vi.fn()
    render(<DayGroup day={dayOf(ledgerEvent())} onOpen={onOpen} />)

    expect(screen.getByRole('link', { name: 'Lidl' }).getAttribute('href')).toBe('?payee=lidl')
    expect(onOpen).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: /^Lidl,/ }))
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ payeeKey: 'lidl' }))
  })

  it('offers the payee once to keyboard users, through the name', () => {
    render(<DayGroup day={dayOf(ledgerEvent())} onOpen={vi.fn()} />)

    expect(screen.getAllByRole('link')).toHaveLength(1)
  })

  it('shows the year on a day from an earlier year, and leaves it out this year', () => {
    render(<DayGroup day={dayOf(ledgerEvent({ date: '2025-12-24' as IsoDate }))} onOpen={vi.fn()} />)
    expect(screen.getByRole('heading').textContent).toContain('2025')
    cleanup()

    render(<DayGroup day={dayOf(ledgerEvent())} onOpen={vi.fn()} />)
    expect(screen.getByRole('heading').textContent).not.toContain('2026')
  })

  it('has no payee link for a move between accounts', () => {
    render(<DayGroup day={dayOf(ledgerEvent({ id: '00000000-0000-0000-0000-000000000009' as Uuid, kind: 'move' }))} onOpen={vi.fn()} />)

    expect(screen.queryByRole('link')).toBeNull()
  })
})

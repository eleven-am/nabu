import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { IsoDate } from '@/lib/contract/types'
import { frames } from '../data/flow'
import { charts } from '../data/trend'
import { FlowSection } from './FlowSection'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useFlowViewModel', () => ({ useFlowViewModel: () => model.current }))
vi.mock('@tanstack/react-router', () => {
  const router = { Link: ({ children }: { children: unknown }) => <a href="/transactions">{children as never}</a> }
  return { ...router, createLink: () => router.Link }
})
vi.mock('./CategoryBreakdown', () => ({ CategoryBreakdown: () => null }))

function view(overrides: Record<string, unknown>) {
  return {
    view: {
      state: 'ready',
      flow: { currency: 'EUR', received: '3200', spent: '420', inLine: [], outLine: [], tips: [] },
      bars: [
        { key: '2025-09', label: 'Sep', inflow: 0, outflow: 20, active: false, tip: { title: 'September 2025', rows: [] } },
        { key: '2025-10', label: 'Oct', inflow: 10, outflow: 5, active: false, tip: { title: 'October 2025', rows: [] } },
      ],
      categories: [],
      coverage: null,
    },
    trend: { state: 'empty' },
    frame: 'all',
    frames,
    currency: 'EUR',
    currencyOptions: [{ value: 'EUR', label: 'EUR' }],
    caption: 'All time',
    span: { from: '2025-09-01' as IsoDate, to: '2026-12-07' as IsoDate },
    canGoBack: false,
    canGoForward: false,
    previous: vi.fn(),
    next: vi.fn(),
    setFrame: vi.fn(),
    setCurrency: vi.fn(),
    openMonth: vi.fn(),
    openBar: vi.fn(),
    chart: 'spending',
    charts,
    setChart: vi.fn(),
    ...overrides,
  }
}

const selection = { active: { currency: 'EUR', total: '0', accountsWithoutBalance: 0 }, others: [], currencies: ['EUR'] }

describe('FlowSection all-time frame', () => {
  afterEach(cleanup)

  it('offers All time next to Month and Year and switches to it', () => {
    const current = view({ frame: 'month' })
    model.current = current
    render(<FlowSection selection={selection as never} />)

    fireEvent.click(screen.getByRole('radio', { name: 'All time' }))

    expect(screen.getAllByRole('radiogroup', { name: 'Time frame' })[0]?.textContent).toBe('MonthYearAll time')
    expect(current.setFrame).toHaveBeenCalledWith('all')
  })

  it('names the period and offers no arrows', () => {
    model.current = view({})
    render(<FlowSection selection={selection as never} />)

    expect(screen.getByText('All time', { selector: 'span' })).toBeTruthy()
    expect(screen.queryByLabelText(/Previous/)).toBeNull()
    expect(screen.queryByLabelText(/Next/)).toBeNull()
  })

  it('shows the received and spent totals of the whole period', () => {
    model.current = view({})
    render(<FlowSection selection={selection as never} />)

    expect(screen.getByText('Received')).toBeTruthy()
    expect(screen.getByText('Spent')).toBeTruthy()
  })

  it('opens a month from its bar', () => {
    const current = view({})
    model.current = current
    render(<FlowSection selection={selection as never} />)

    fireEvent.click(screen.getByText('Oct'))

    expect(current.openBar).toHaveBeenCalledWith('2025-10')
  })
})

describe('FlowSection chart switch', () => {
  afterEach(cleanup)

  it('offers Spending and Balance and asks for the chosen one', () => {
    const current = view({})
    model.current = current
    render(<FlowSection selection={selection as never} />)

    fireEvent.click(screen.getByRole('radio', { name: 'Balance' }))

    expect(screen.getByRole('radio', { name: 'Spending' }).getAttribute('aria-checked')).toBe('true')
    expect(current.setChart).toHaveBeenCalledWith('balance')
  })

  it('draws only the balance line and its start and end under Balance', () => {
    model.current = view({ chart: 'balance', trend: { state: 'ready', values: ['100', '250'], tips: [], start: '100', end: '250' } })
    render(<FlowSection selection={selection as never} />)

    expect(screen.getByLabelText('Balance over time')).toBeTruthy()
    expect(screen.queryByText('Received')).toBeNull()
    expect(screen.getByText('€250.00', { selector: '.sr-only' })).toBeTruthy()
  })

  it('draws the spending chart and its totals under Spending', () => {
    model.current = view({})
    render(<FlowSection selection={selection as never} />)

    expect(screen.queryByLabelText('Balance over time')).toBeNull()
    expect(screen.getByText('Received')).toBeTruthy()
  })
})

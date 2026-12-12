import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { OverviewPage } from './OverviewPage'

const model = vi.hoisted(() => ({ upcoming: undefined as unknown, notice: { state: 'empty' } as unknown }))

vi.mock('../hooks/useOverviewViewModel', () => ({
  useOverviewViewModel: () => ({
    holdings: {
      state: 'ready',
      active: { currency: 'DKK', total: '0', accountsWithoutBalance: 0 },
      others: [{ currency: 'EUR', total: '-364.01', accountsWithoutBalance: 0 }],
      currencies: ['EUR', 'DKK'],
    },
    notice: model.notice,
    firstStep: 'bank',
  }),
}))

vi.mock('@/features/recurring/hooks/useUpcomingBillsViewModel', () => ({ useUpcomingBillsViewModel: () => model.upcoming }))

vi.mock('./FlowSection', () => ({
  FlowSection: ({ selection }: { selection?: { active: { currency: string } } }) => <div>Flow currency {selection?.active.currency ?? 'missing'}</div>,
}))

vi.mock('@/features/sync/components/SyncStatus', () => ({ SyncStatus: () => null }))

describe('OverviewPage', () => {
  afterEach(cleanup)

  beforeEach(() => {
    model.notice = { state: 'empty' }
    model.upcoming = {
      state: 'ready',
      due: [{ key: 'EUR', text: '€120.50 due in the next 14 days' }],
      shortfalls: [{ key: 'account-1-EUR', text: 'Checking may not cover €16.50 due (balance €12.00)' }],
      notices: [],
    }
  })

  it('uses the selected holding for both the hero and the flow section', () => {
    render(<OverviewPage />)

    expect(screen.getByText(/kr/, { selector: '.sr-only' })).toBeTruthy()
    expect(screen.getByText('Flow currency DKK')).toBeTruthy()
  })

  it('lists what is due soon and warns about an account that may not cover it', () => {
    render(<OverviewPage />)

    expect(screen.getByText('€120.50 due in the next 14 days')).toBeTruthy()
    expect(screen.getByText('Checking may not cover €16.50 due (balance €12.00)')).toBeTruthy()
  })

  it('says so when the upcoming bills could not be loaded', () => {
    model.upcoming = { state: 'error', failure: { kind: 'network' } }

    render(<OverviewPage />)

    expect(screen.getByText('nabu could not be reached. Check your connection.')).toBeTruthy()
  })

  it('says so when what needs attention could not be loaded', () => {
    model.notice = { state: 'error', failure: { kind: 'forbidden' } }

    render(<OverviewPage />)

    expect(screen.getByText('You do not have access to this.')).toBeTruthy()
  })

  it('shows no upcoming lines while the bills are loading or when none are due', () => {
    model.upcoming = { state: 'empty' }

    render(<OverviewPage />)

    expect(screen.queryByText(/due in the next/)).toBeNull()
  })
})

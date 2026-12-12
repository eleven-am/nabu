import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PayeeSheet } from './PayeeSheet'

const loadMore = vi.fn()
let hasMore = true

vi.mock('../hooks/usePayeeSheetTarget', () => ({ usePayeeSheetTarget: () => ({ payeeKey: 'edf', close: () => undefined }) }))

vi.mock('../hooks/usePayeeViewModel', () => ({
  usePayeeViewModel: () => ({
    view: {
      state: 'ready',
      payeeKey: 'edf',
      name: 'EDF',
      logoUrl: null,
      website: null,
      category: { name: 'Utilities', color: 'blue' },
      categoryId: null,
      stats: null,
      series: [],
      months: [],
      aliases: [],
      ownAccount: false,
    },
    hasMore,
    loadingMore: false,
    loadMore,
    busy: false,
    stalled: false,
    panel: 'none',
    togglePanel: () => undefined,
    categoryOptions: [],
    website: '',
    editWebsite: () => undefined,
    openTransaction: () => undefined,
    openSeries: () => undefined,
  }),
}))

vi.mock('@/ui/Sheet', () => ({
  Sheet: ({ title, children }: { title: string; children: unknown }) => (
    <section role="dialog" aria-label={title}>
      {children as never}
    </section>
  ),
}))

class VisibleAtOnce {
  constructor(private readonly onChange: (entries: { isIntersecting: boolean }[]) => void) {}
  observe() {
    this.onChange([{ isIntersecting: true }])
  }
  disconnect() {}
}

beforeEach(() => {
  loadMore.mockClear()
  vi.stubGlobal('IntersectionObserver', VisibleAtOnce)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('the payee sheet transaction list', () => {
  it('loads the next page when its end scrolls into view, without a button', async () => {
    hasMore = true
    render(<PayeeSheet />)
    await screen.findByRole('dialog', { name: 'EDF' })
    expect(loadMore).toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull()
  })

  it('says it is complete and stops loading once every page is shown', async () => {
    hasMore = false
    render(<PayeeSheet />)
    await screen.findByRole('dialog', { name: 'EDF' })
    expect(loadMore).not.toHaveBeenCalled()
    expect(screen.getByText('That is everything.')).toBeTruthy()
  })
})

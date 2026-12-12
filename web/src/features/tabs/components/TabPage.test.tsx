import type { ReactNode } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TabPage } from './TabPage'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useTabViewModel', () => ({ useTabViewModel: () => model.current }))
vi.mock('@tanstack/react-router', () => {
  const Link = ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a>
  return { Link, createLink: () => Link }
})
vi.mock('@/features/transactions/components/LedgerMonths', () => ({ LedgerMonths: () => <div>ledger rows</div> }))

const documentUrl = '/v1/tabs/t1.pdf?timezone=Europe%2FParis'

function viewModel(change: Record<string, unknown> = {}, tab: Record<string, unknown> = {}) {
  return {
    detail: { state: 'ready', tab: { id: 't1', name: 'London & Paris', note: 'Trip', span: '28 Nov – 3 Dec 2026', spent: [{ amount: '963.53', currency: 'EUR' }], count: 31, days: 6, printable: true, ...tab } },
    months: { state: 'ready', months: [] },
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
    documentUrl,
    draft: null,
    failure: null,
    saving: false,
    deleting: false,
    startEditing: vi.fn(),
    editDraft: vi.fn(),
    cancelEditing: vi.fn(),
    saveDraft: vi.fn(),
    deleteTab: vi.fn(),
    addTransactions: vi.fn(),
    openTransaction: vi.fn(),
    ...change,
  }
}

describe('TabPage', () => {
  afterEach(cleanup)

  it('shows the tab’s summary, its transactions and a PDF download', () => {
    model.current = viewModel()

    render(<TabPage />)

    expect(screen.getByRole('heading', { name: 'London & Paris' })).toBeTruthy()
    expect(screen.getByText('Trip')).toBeTruthy()
    expect(screen.getByText('28 Nov – 3 Dec 2026')).toBeTruthy()
    expect(screen.getByText('31')).toBeTruthy()
    expect(screen.getByText('6')).toBeTruthy()
    expect(screen.getByText('ledger rows')).toBeTruthy()
    const download = screen.getByRole('link', { name: 'Download PDF' })
    expect(download.getAttribute('href')).toBe(documentUrl)
    expect(download.hasAttribute('download')).toBe(true)
  })

  it('offers no PDF for a tab without transactions', () => {
    model.current = viewModel({}, { printable: false, count: 0 })

    render(<TabPage />)

    expect(screen.queryByRole('link', { name: 'Download PDF' })).toBeNull()
  })

  it('adds transactions, renames and deletes the tab', () => {
    const view = viewModel()
    model.current = view
    render(<TabPage />)

    fireEvent.click(screen.getByRole('button', { name: 'Add transactions' }))
    fireEvent.click(screen.getByRole('button', { name: 'Rename' }))
    fireEvent.click(screen.getByRole('button', { name: 'Delete London & Paris' }))
    fireEvent.click(screen.getByRole('button', { name: 'Delete London & Paris' }))

    expect(view.addTransactions).toHaveBeenCalled()
    expect(view.startEditing).toHaveBeenCalled()
    expect(view.deleteTab).toHaveBeenCalled()
  })

  it('edits the name and note while renaming', () => {
    const view = viewModel({ draft: { name: 'London & Paris', note: 'Trip' } })
    model.current = view
    render(<TabPage />)

    fireEvent.change(screen.getByRole('textbox', { name: 'Note' }), { target: { value: 'With Sam' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(view.editDraft).toHaveBeenCalledWith({ note: 'With Sam' })
    expect(view.saveDraft).toHaveBeenCalled()
  })

  it('says so when the tab no longer exists', () => {
    model.current = viewModel({ detail: { state: 'empty' } })

    render(<TabPage />)

    expect(screen.getByText('This tab no longer exists.')).toBeTruthy()
  })
})

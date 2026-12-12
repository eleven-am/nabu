import type { ReactNode } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { TransactionsPage } from './TransactionsPage'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useTransactionsViewModel', () => ({ useTransactionsViewModel: () => model.current }))
vi.mock('@tanstack/react-router', () => {
  const router = { Link: ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a> }
  return { ...router, createLink: () => router.Link }
})
vi.mock('./FilterBar', () => ({ FilterBar: () => null }))
vi.mock('./LedgerMonths', () => ({ LedgerMonths: () => null }))
vi.mock('@/features/categories/SimilarPayeesOffer', () => ({ SimilarPayeesOffer: () => <div>Similar offer</div> }))

function viewModel(reviewable: boolean) {
  return { months: { state: 'empty' }, statementUrl: '/v1/statements/all.pdf?from=2026-11-01&to=2026-11-30&timezone=Europe%2FParis', reviewable, prompt: null, picking: false }
}

describe('TransactionsPage', () => {
  afterEach(cleanup)

  beforeEach(() => {
    model.current = viewModel(true)
  })

  it('offers the payee review while filtering to uncategorised transactions', () => {
    render(<TransactionsPage />)

    expect(screen.getByRole('link', { name: 'Review by payee' }).getAttribute('href')).toBe('/review')
  })

  it('does not offer the payee review for any other filter', () => {
    model.current = viewModel(false)

    render(<TransactionsPage />)

    expect(screen.queryByRole('link', { name: 'Review by payee' })).toBeNull()
  })

  it('keeps the listed transactions on screen, marked busy, while new results load', () => {
    model.current = { ...viewModel(false), months: { state: 'ready', updating: true, months: [] }, updating: true }

    render(<TransactionsPage />)

    expect(screen.getByRole('group', { name: 'Transactions' }).getAttribute('aria-busy')).toBe('true')
  })

  it('downloads the statement the view model names', () => {
    render(<TransactionsPage />)

    const link = screen.getByRole('link', { name: 'Download statement' })
    expect(link.getAttribute('href')).toBe('/v1/statements/all.pdf?from=2026-11-01&to=2026-11-30&timezone=Europe%2FParis')
    expect(link.hasAttribute('download')).toBe(true)
  })

  it('shows the similar payees offer after a merchant assignment', () => {
    render(<TransactionsPage />)

    expect(screen.getByText('Similar offer')).toBeTruthy()
  })

  it('asks for the other line while merging and lets the merge be cancelled', () => {
    const cancel = vi.fn()
    model.current = { ...viewModel(false), prompt: { text: 'Pick the line that is the same thing as Lidl.', cancel } }

    render(<TransactionsPage />)

    expect(screen.getByRole('status').textContent).toContain('Pick the line that is the same thing as Lidl.')
    screen.getByRole('button', { name: 'Cancel' }).click()
    expect(cancel).toHaveBeenCalled()
  })
})

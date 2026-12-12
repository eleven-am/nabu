import type { ReactNode } from 'react'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ReviewPage } from './ReviewPage'

vi.mock('@tanstack/react-router', () => {
  const router = { Link: ({ to, search, children }: { to: string; search: Record<string, string>; children: ReactNode }) => <a href={`${to}?${new URLSearchParams(search)}`}>{children}</a> }
  return { ...router, createLink: () => router.Link }
})

const model = vi.hoisted(() => ({ current: undefined as unknown, file: vi.fn(), look: vi.fn(), openPicker: vi.fn() }))

vi.mock('../hooks/useReviewViewModel', () => ({ useReviewViewModel: () => model.current }))
vi.mock('@/features/categories/SimilarPayeesOffer', () => ({ SimilarPayeesOffer: () => <div>Similar offer</div> }))

const row = {
  payeeKey: 'bakery',
  name: 'The Bakery',
  logoUrl: null,
  activity: '3 payments · last 4 Dec 2026',
  totals: [{ currency: 'EUR', amount: '25.500' }],
}

describe('ReviewPage', () => {
  afterEach(cleanup)

  beforeEach(() => {
    model.file.mockReset()
    model.openPicker.mockReset()
    model.current = {
      view: { state: 'ready', rows: [row] },
      options: [
        { id: 'c-dining', name: 'Dining', color: '#111', current: false },
        { id: 'c-pets', name: 'Pets', color: '#222', current: false },
      ],
      pickerFor: null,
      openPicker: model.openPicker,
      file: model.file,
      busy: false,
      toLook: [],
      look: model.look,
      prompt: null,
      picking: false,
    }
  })

  it('lists each payee that needs a category with its payments', () => {
    render(<ReviewPage />)

    expect(screen.getByText('The Bakery')).toBeTruthy()
    expect(screen.getByText(/3 payments/)).toBeTruthy()
    expect(screen.getByText('Similar offer')).toBeTruthy()
  })

  it('opens the category picker for a payee instead of a select', () => {
    render(<ReviewPage />)

    expect(screen.queryByRole('combobox')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Choose a category for The Bakery' }))

    expect(model.openPicker).toHaveBeenCalledWith(row)
  })

  it('files a payee under the category picked in the picker', () => {
    model.current = { ...(model.current as object), pickerFor: 'bakery' }
    render(<ReviewPage />)

    fireEvent.click(within(screen.getByRole('group', { name: 'Category for The Bakery' })).getByRole('button', { name: 'Pets' }))

    expect(model.file).toHaveBeenCalledWith(row, expect.objectContaining({ id: 'c-pets', name: 'Pets' }))
  })

  it('says everything is categorised when no payee is left', () => {
    model.current = { ...(model.current as object), view: { state: 'empty' } }

    render(<ReviewPage />)

    expect(screen.getByText('Everything is categorised.')).toBeTruthy()
  })

  it('sends the payments with no payee to the uncategorised transactions instead of offering a category', () => {
    model.current = { ...(model.current as object), view: { state: 'ready', rows: [{ ...row, payeeKey: null, name: 'Other payments' }] } }

    render(<ReviewPage />)

    expect(screen.getByRole('link', { name: 'File them one by one' }).getAttribute('href')).toBe('/transactions?category=none&direction=debit')
    expect(screen.queryByRole('button', { name: 'Choose a category for Other payments' })).toBeNull()
  })

  it('lists the events that need a look with their question and opens one when picked', () => {
    const doubtful = { id: 'e1', name: 'Jean Dupont', date: '2026-11-15', when: '15 Nov 2026', amount: '300.000', currency: 'EUR', shownDirection: 'debit', category: null, categoryLabel: { name: 'Uncategorised', color: '#999' }, openLabel: 'Jean Dupont, €300.00, Uncategorised', logoUrl: null, doubtNote: 'This might be a move between your accounts.' }
    model.current = { ...(model.current as object), toLook: [doubtful] }

    render(<ReviewPage />)

    expect(screen.getByRole('region', { name: 'Needs a look' })).toBeTruthy()
    expect(screen.getByText(/This might be a move between your accounts/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Jean Dupont/ }))
    expect(model.look).toHaveBeenCalledWith(doubtful)
  })

  it('leaves the group out when nothing needs a look', () => {
    render(<ReviewPage />)

    expect(screen.queryByRole('region', { name: 'Needs a look' })).toBeNull()
  })
})

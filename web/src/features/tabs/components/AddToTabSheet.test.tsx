import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AddToTabSheet } from './AddToTabSheet'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useAddToTabViewModel', () => ({ useAddToTabViewModel: () => model.current }))
vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))

function viewModel(change: Record<string, unknown> = {}) {
  return {
    open: true,
    title: 'Add to London & Paris',
    period: { from: '2026-11-28', to: '2026-12-05' },
    rows: {
      state: 'ready',
      rows: [
        { id: 'e1', name: 'RH Paris', detail: '28 Nov · Amex', amount: '182.60', currency: 'EUR', direction: 'debit', picked: true },
        { id: 'e2', name: 'Apple.com/Bill', detail: '29 Nov · Amex', amount: '9.99', currency: 'EUR', direction: 'debit', picked: false },
      ],
      listed: 2,
    },
    pickedCount: 1,
    selection: '1 of 2 selected',
    busy: false,
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
    setFrom: vi.fn(),
    setTo: vi.fn(),
    toggle: vi.fn(),
    confirm: vi.fn(),
    close: vi.fn(),
    ...change,
  }
}

describe('AddToTabSheet', () => {
  afterEach(cleanup)

  it('ticks the picked transactions of the chosen days and adds them', () => {
    const view = viewModel()
    model.current = view
    render(<AddToTabSheet />)

    expect((screen.getByRole('checkbox', { name: /RH Paris/ }) as HTMLInputElement).checked).toBe(true)
    fireEvent.click(screen.getByRole('checkbox', { name: /Apple.com\/Bill/ }))
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-12-10' } })
    expect(screen.getByText('1 of 2 selected')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Add 1 to tab' }))

    expect(view.toggle).toHaveBeenCalledWith('e2')
    expect(view.setTo).toHaveBeenCalledWith('2026-12-10')
    expect(view.confirm).toHaveBeenCalled()
  })

  it('cannot add until something is ticked', () => {
    model.current = viewModel({ pickedCount: 0, selection: '0 of 2 selected' })

    render(<AddToTabSheet />)

    expect((screen.getByRole('button', { name: 'Add 0 to tab' }) as HTMLButtonElement).disabled).toBe(true)
  })
})

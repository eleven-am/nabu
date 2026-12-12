import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SimilarPayeesOffer } from './SimilarPayeesOffer'

const model = vi.hoisted(() => ({ current: undefined as unknown, confirm: vi.fn(), dismiss: vi.fn() }))

vi.mock('./hooks/useSimilarPayeesOfferViewModel', () => ({ useSimilarPayeesOfferViewModel: () => model.current }))

describe('SimilarPayeesOffer', () => {
  afterEach(cleanup)

  beforeEach(() => {
    model.confirm.mockReset()
    model.dismiss.mockReset()
    model.current = {
      offer: {
        headline: 'Also file 2 similar payees under Pets?',
        payees: [
          { payeeKey: 'ps5521', name: 'PS5521', category: null },
          { payeeKey: 'ps7788', name: 'PS7788', category: 'Dining' },
        ],
      },
      categoryName: 'Pets',
      busy: false,
      confirm: model.confirm,
      dismiss: model.dismiss,
    }
  })

  it('names the payees and the category they would be filed under', () => {
    render(<SimilarPayeesOffer />)

    expect(screen.getByText('Also file 2 similar payees under Pets?')).toBeTruthy()
    expect(screen.getByText('PS5521')).toBeTruthy()
    expect(screen.getByText(/now Dining/)).toBeTruthy()
  })

  it('confirms the offer', () => {
    render(<SimilarPayeesOffer />)

    fireEvent.click(screen.getByRole('button', { name: 'File under Pets' }))

    expect(model.confirm).toHaveBeenCalledTimes(1)
  })

  it('dismisses the offer', () => {
    render(<SimilarPayeesOffer />)

    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))

    expect(model.dismiss).toHaveBeenCalledTimes(1)
  })

  it('renders nothing when there is no offer', () => {
    model.current = { offer: null, categoryName: '', busy: false, confirm: model.confirm, dismiss: model.dismiss }

    const { container } = render(<SimilarPayeesOffer />)

    expect(container.innerHTML).toBe('')
  })
})

import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Uuid } from '@/lib/contract/types'
import { TabMembership } from './TabMembership'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useTabMembershipViewModel', () => ({ useTabMembershipViewModel: () => model.current }))

function viewModel(change: Record<string, unknown> = {}) {
  return {
    options: {
      state: 'ready',
      tabs: [
        { id: 't1', name: 'London & Paris', added: true },
        { id: 't2', name: 'Moving flat', added: false },
      ],
    },
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
    busy: false,
    draft: null,
    failure: null,
    startNew: vi.fn(),
    editDraft: vi.fn(),
    cancelNew: vi.fn(),
    submitNew: vi.fn(),
    toggle: vi.fn(),
    ...change,
  }
}

describe('TabMembership', () => {
  afterEach(cleanup)

  it('marks the tabs holding the transaction and toggles membership', () => {
    const view = viewModel()
    model.current = view
    render(<TabMembership eventId={'e1' as Uuid} />)

    expect(screen.getByRole('button', { name: 'Remove from London & Paris' }).textContent).toBe('✓ Added')
    fireEvent.click(screen.getByRole('button', { name: 'Remove from London & Paris' }))
    fireEvent.click(screen.getByRole('button', { name: 'Add to Moving flat' }))

    expect(view.toggle).toHaveBeenNthCalledWith(1, 't1', 'London & Paris', true)
    expect(view.toggle).toHaveBeenNthCalledWith(2, 't2', 'Moving flat', false)
  })

  it('creates a new tab from the transaction', () => {
    const view = viewModel({ draft: 'Gifts' })
    model.current = view
    render(<TabMembership eventId={'e1' as Uuid} />)

    fireEvent.click(screen.getByRole('button', { name: 'Create tab' }))

    expect(view.submitNew).toHaveBeenCalled()
  })
})

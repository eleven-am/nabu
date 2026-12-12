import type { ReactNode } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TabsPage } from './TabsPage'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useTabsViewModel', () => ({ useTabsViewModel: () => model.current }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ params, children, className }: { params: { tabId: string }; children: ReactNode; className?: string }) => (
    <a href={`/tabs/${params.tabId}`} className={className}>
      {children}
    </a>
  ),
}))

function viewModel(change: Record<string, unknown> = {}) {
  return {
    view: { state: 'ready', tabs: [{ id: 't1', name: 'London & Paris', summary: '28 Nov – 3 Dec 2026 · 31 transactions', spent: [{ amount: '963.53', currency: 'EUR' }] }] },
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
    draft: null,
    failure: null,
    creating: false,
    startNew: vi.fn(),
    editDraft: vi.fn(),
    cancelNew: vi.fn(),
    submitNew: vi.fn(),
    ...change,
  }
}

describe('TabsPage', () => {
  afterEach(cleanup)

  it('links each tab to its page with its span and count', () => {
    model.current = viewModel()

    render(<TabsPage />)

    const link = screen.getByRole('link', { name: /London & Paris/ })
    expect(link.getAttribute('href')).toBe('/tabs/t1')
    expect(link.textContent).toContain('28 Nov – 3 Dec 2026 · 31 transactions')
  })

  it('starts a new tab and creates it by name', () => {
    const start = viewModel()
    model.current = start
    render(<TabsPage />)
    fireEvent.click(screen.getByRole('button', { name: 'New tab' }))
    expect(start.startNew).toHaveBeenCalled()
    cleanup()

    const naming = viewModel({ draft: 'Moving flat' })
    model.current = naming
    render(<TabsPage />)
    fireEvent.change(screen.getByRole('textbox', { name: 'Tab name' }), { target: { value: 'Moving flat!' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create tab' }))

    expect(naming.editDraft).toHaveBeenCalledWith('Moving flat!')
    expect(naming.submitNew).toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'New tab' })).toBeNull()
  })

  it('says so when there are no tabs yet', () => {
    model.current = viewModel({ view: { state: 'empty' } })

    render(<TabsPage />)

    expect(screen.getByText(/No tabs yet/)).toBeTruthy()
  })
})

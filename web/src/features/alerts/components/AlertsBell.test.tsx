import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AlertsBell } from './AlertsBell'

const model = vi.hoisted(() => ({
  state: undefined as unknown as Record<string, unknown>,
  toggle: vi.fn(),
  close: vi.fn(),
  dismissAlert: vi.fn(),
}))

vi.mock('../hooks/useAlertsViewModel', () => ({ useAlertsViewModel: () => ({ ...model.state, toggle: model.toggle, close: model.close, dismissAlert: model.dismissAlert }) }))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a>,
}))

vi.mock('@/ui/MerchantMark', () => ({ MerchantMark: () => null }))

const item = { id: 'a1', text: 'Netflix €12.99 → €15.99 · since 3 Dec', to: '/recurring', unread: true, logoUrl: null }

describe('AlertsBell', () => {
  afterEach(cleanup)

  beforeEach(() => {
    model.toggle.mockClear()
    model.close.mockClear()
    model.dismissAlert.mockClear()
    model.state = { open: false, list: { state: 'ready', items: [item] }, unread: 1 }
  })

  it('shows the unread count on the bell and opens on click', () => {
    render(<AlertsBell />)

    expect(screen.getByLabelText('Alerts, 1 unread').textContent).toContain('1')
    fireEvent.click(screen.getByLabelText('Alerts, 1 unread'))
    expect(model.toggle).toHaveBeenCalledTimes(1)
  })

  it('shows no badge when everything is read', () => {
    model.state = { open: false, list: { state: 'ready', items: [] }, unread: 0 }

    render(<AlertsBell />)

    expect(screen.getByLabelText('Alerts').textContent).toBe('')
  })

  it('lists the alerts with a link to the recurring page and a dismiss button', () => {
    model.state = { ...model.state, open: true }

    render(<AlertsBell />)

    expect(screen.getByText('Netflix €12.99 → €15.99 · since 3 Dec').closest('a')?.getAttribute('href')).toBe('/recurring')
    fireEvent.click(screen.getByText('Dismiss'))
    expect(model.dismissAlert).toHaveBeenCalledWith('a1')
  })

  it('says so when there is nothing to tell', () => {
    model.state = { open: true, list: { state: 'empty' }, unread: 0 }

    render(<AlertsBell />)

    expect(screen.getByText('Nothing to tell you about.')).toBeTruthy()
  })

  it('shows nothing while the alerts are loading, not an empty message', () => {
    model.state = { open: true, list: { state: 'loading' }, unread: 0 }

    render(<AlertsBell />)

    expect(screen.queryByText('Nothing to tell you about.')).toBeNull()
  })

  it('closes on Escape and gives focus back to the bell', () => {
    const { rerender } = render(<AlertsBell />)
    const bell = screen.getByLabelText('Alerts, 1 unread')
    bell.focus()
    model.state = { ...model.state, open: true }
    rerender(<AlertsBell />)

    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    expect(model.close).toHaveBeenCalledTimes(1)

    model.state = { ...model.state, open: false }
    rerender(<AlertsBell />)
    expect(document.activeElement).toBe(bell)
  })

  it('says so when the alerts could not be loaded', () => {
    model.state = { open: true, list: { state: 'error', failure: { kind: 'network' } }, unread: 0 }

    render(<AlertsBell />)

    expect(screen.getByText('nabu could not be reached. Check your connection.')).toBeTruthy()
  })
})

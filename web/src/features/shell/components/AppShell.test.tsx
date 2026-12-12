import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AppShell } from './AppShell'

const shell = vi.hoisted(() => ({ menuOpen: false, toggleMenu: vi.fn(), closeMenu: vi.fn() }))

vi.mock('../hooks/useShellViewModel', () => ({
  useShellViewModel: () => ({
    items: [{ to: '/', label: 'Overview', active: true }],
    menuOpen: shell.menuOpen,
    toggleMenu: shell.toggleMenu,
    closeMenu: shell.closeMenu,
    announcement: null,
    announcementLeaving: false,
    dismissAnnouncement: vi.fn(),
    announcementSettled: vi.fn(),
  }),
}))
vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a>, Outlet: () => null }))
vi.mock('@/features/alerts/components/AlertsBell', () => ({ AlertsBell: () => null }))
vi.mock('@/ui/SheetHost', () => ({ SheetHost: () => null }))

describe('mobile menu', () => {
  afterEach(cleanup)

  beforeEach(() => {
    shell.menuOpen = false
    shell.closeMenu.mockClear()
  })

  it('closes on Escape and gives focus back to the menu button', () => {
    const { rerender } = render(<AppShell />)
    const toggle = screen.getByRole('button', { name: 'Menu' })
    toggle.focus()
    shell.menuOpen = true
    rerender(<AppShell />)

    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    expect(shell.closeMenu).toHaveBeenCalledTimes(1)

    shell.menuOpen = false
    rerender(<AppShell />)
    expect(document.activeElement).toBe(toggle)
  })
})

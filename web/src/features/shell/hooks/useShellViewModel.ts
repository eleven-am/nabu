import { useCallback, useMemo } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { useAnnouncement, useAnnouncerActions } from '@/lib/announce/announcer'
import { useMobileMenuActions, useMobileMenuState } from '../state/menu'

export const navigation = [
  { to: '/', label: 'Overview' },
  { to: '/transactions', label: 'Transactions' },
  { to: '/accounts', label: 'Accounts' },
  { to: '/recurring', label: 'Recurring' },
  { to: '/tabs', label: 'Tabs' },
  { to: '/settings', label: 'Settings' },
] as const

export function useShellViewModel() {
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  const announcement = useAnnouncement((state) => state.current)
  const announcementLeaving = useAnnouncement((state) => state.leaving)
  const { dismiss, settle } = useAnnouncerActions()
  const menuOpen = useMobileMenuState((state) => state.open)
  const { toggle, close } = useMobileMenuActions()

  const items = useMemo(() => navigation.map((item) => ({ ...item, active: item.to === '/' ? pathname === '/' : pathname.startsWith(item.to) })), [pathname])

  const handleDismiss = useCallback(() => {
    if (announcement) dismiss(announcement.id)
  }, [announcement, dismiss])

  const handleSettled = useCallback(() => {
    if (announcement) settle(announcement.id)
  }, [announcement, settle])

  return { items, menuOpen, toggleMenu: toggle, closeMenu: close, announcement, announcementLeaving, dismissAnnouncement: handleDismiss, announcementSettled: handleSettled }
}

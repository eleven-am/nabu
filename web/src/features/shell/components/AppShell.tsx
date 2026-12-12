import { Link, Outlet } from '@tanstack/react-router'
import { cx } from '@/ui/cx'
import { Button } from '@/ui/Button'
import { AlertsBell } from '@/features/alerts/components/AlertsBell'
import { Popover } from '@/ui/Popover'
import { SheetHost } from '@/ui/SheetHost'
import { useShellViewModel } from '../hooks/useShellViewModel'

export function AppShell() {
  const shell = useShellViewModel()
  return (
    <div className="min-h-dvh">
      <header className="sticky top-0 z-30 bg-paper/95 pt-[env(safe-area-inset-top)] backdrop-blur-md">
        <div className="mx-auto flex h-[var(--header-h)] max-w-[1080px] items-center justify-between px-6 md:px-10">
        <Link to="/" onClick={shell.closeMenu} className="text-[19px] font-medium leading-none tracking-[-0.04em] text-ink">
          nabu
        </Link>
        <nav className="hidden items-baseline gap-7 md:flex" aria-label="Main">
          {shell.items.map((item) => (
            <Link key={item.to} to={item.to} className={cx('text-[13px] transition-colors duration-300', item.active ? 'text-ink' : 'text-ink-3 hover:text-ink-2')}>
              {item.label}
            </Link>
          ))}
        </nav>
        <AlertsBell />
        <Button tone="text" onClick={shell.toggleMenu} aria-expanded={shell.menuOpen} className="md:hidden">
          {shell.menuOpen ? 'Close' : 'Menu'}
        </Button>
        </div>
      </header>
      <Popover label="Menu" open={shell.menuOpen} onClose={shell.closeMenu} className="fixed inset-x-0 bottom-0 top-[calc(var(--header-h)+env(safe-area-inset-top))] bg-paper px-6 pt-10 md:hidden">
        <nav className="flex flex-col gap-1" aria-label="Main">
          {shell.items.map((item) => (
            <Link key={item.to} to={item.to} onClick={shell.closeMenu} className={cx('py-2 text-[30px] font-light tracking-[-0.035em]', item.active ? 'text-ink' : 'text-ink-3')}>
              {item.label}
            </Link>
          ))}
        </nav>
      </Popover>
      <main className="mx-auto max-w-[1080px] px-6 pb-24 pt-10 md:px-10 md:pb-32 md:pt-20">
        <Outlet />
      </main>
      <SheetHost />
      <div role="status" className="pointer-events-none fixed inset-x-0 bottom-[max(2rem,env(safe-area-inset-bottom))] z-40 flex justify-center">
        {shell.announcement ? (
          <button
            key={shell.announcement.id}
            type="button"
            onClick={shell.dismissAnnouncement}
            onAnimationEnd={shell.announcementLeaving ? shell.announcementSettled : undefined}
            className={cx('pointer-events-auto rounded-full bg-surface px-4 py-2 text-[13px]', shell.announcementLeaving ? 'toast-out' : 'toast-in', shell.announcement.tone === 'warn' ? 'text-accent' : 'text-ink-2')}
          >
            {shell.announcement.text}
          </button>
        ) : null}
      </div>
    </div>
  )
}

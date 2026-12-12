import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { TextLink } from '@/ui/TextLink'
import { useLegalPageViewModel } from '../hooks/useLegalPageViewModel'

const shell = 'mx-auto max-w-[720px] px-6'
const activeLink = 'data-[status=active]:text-ink'

export function LegalLinks() {
  return (
    <>
      <TextLink to="/terms" className={activeLink}>
        Terms
      </TextLink>
      <TextLink to="/privacy" className={activeLink}>
        Privacy
      </TextLink>
    </>
  )
}

export function LegalPage({ title, updated, lede, children }: { title: string; updated: string; lede: string; children: ReactNode }) {
  const view = useLegalPageViewModel()
  return (
    <div className="min-h-dvh bg-paper text-[15px] leading-[1.65] text-ink">
      <header className={`${shell} flex items-baseline justify-between py-7`}>
        <Link to="/" className="font-display text-[20px] tracking-[-0.03em] text-ink">
          nabu
        </Link>
        <nav aria-label="Legal" className="flex gap-6">
          <LegalLinks />
          <TextLink to={view.entry.to}>{view.entry.label}</TextLink>
        </nav>
      </header>
      <main className={`${shell} pb-10 pt-14`}>
        <p className="mb-3.5 text-[13px] text-ink-3">Last updated {updated}</p>
        <h1 className="font-display text-[34px] font-light leading-none tracking-[-0.035em]">{title}</h1>
        <p className="mb-12 mt-[22px] max-w-[56ch] text-[17px] text-ink-2">{lede}</p>
        {children}
      </main>
      <footer className={`${shell} flex gap-5 border-t border-line-strong pb-14 pt-7 text-[13px] text-ink-3`}>
        <span className="mr-auto">nabu · built by Roy Ossai · open source under GPL v3</span>
        <LegalLinks />
      </footer>
    </div>
  )
}

export function LegalSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border-t border-line py-[26px] [&_p:last-child]:mb-0">
      <h2 className="mb-2.5 text-[13px] text-ink-3">{title}</h2>
      {children}
    </section>
  )
}

export function LegalParagraph({ children }: { children: ReactNode }) {
  return <p className="mb-2.5 max-w-[62ch]">{children}</p>
}

export function ProjectLink({ children }: { children: ReactNode }) {
  return (
    <a href="https://github.com/eleven-am/nabu" className="underline decoration-line-strong underline-offset-[3px] hover:decoration-accent">
      {children}
    </a>
  )
}

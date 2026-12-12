import { useId, type ReactNode } from 'react'

export function PageHeader({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <header className="rise mb-12 flex flex-wrap items-end justify-between gap-4 md:mb-16">
      <h1 className="text-[28px] font-light leading-none tracking-[-0.035em] text-ink md:text-[34px]">{title}</h1>
      {children ? <div className="flex items-center gap-3">{children}</div> : null}
    </header>
  )
}

export function Section({ title, aside, children, className }: { title: string; aside?: ReactNode; children: ReactNode; className?: string }) {
  const headingId = useId()
  return (
    <section aria-labelledby={headingId} className={className}>
      <div className="mb-3 flex items-baseline justify-between gap-4">
        <h2 id={headingId} className="text-[13px] text-ink-3">
          {title}
        </h2>
        {aside}
      </div>
      {children}
    </section>
  )
}

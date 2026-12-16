import type { ReactNode } from 'react'
import { Horizon } from './Horizon'

export function AuthLayout({ children }: { children: ReactNode }) {
  return (
    <div className="grain grid min-h-dvh grid-cols-1 lg:grid-cols-[1.15fr_1fr]">
      <section className="relative hidden overflow-hidden border-r border-line lg:block">
        <Horizon />
        <div className="absolute inset-x-14 bottom-14">
          <p className="font-display text-[56px] font-light leading-none tracking-[-0.05em] text-ink">nabu</p>
          <p className="mt-5 max-w-sm text-[14px] leading-relaxed text-ink-2">Every account, every currency, one quiet ledger. Your banks, read gently and kept to yourself.</p>
        </div>
      </section>
      <section className="flex items-center justify-center px-8 py-16">{children}</section>
    </div>
  )
}

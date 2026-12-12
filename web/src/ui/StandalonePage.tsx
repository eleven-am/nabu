import type { ReactNode } from 'react'

export function StandalonePage({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-dvh flex-col px-6 pb-[max(2rem,env(safe-area-inset-bottom))] pt-[max(1.75rem,env(safe-area-inset-top))] md:px-10 md:pt-10">
      <p className="text-[19px] font-medium leading-none tracking-[-0.04em] text-ink">nabu</p>
      <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center py-16">{children}</main>
    </div>
  )
}

import type { ReactNode } from 'react'

export function SignInLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} className="inline-flex h-9 items-center rounded-full bg-ink px-4 text-[13px] font-medium text-paper">
      {children}
    </a>
  )
}

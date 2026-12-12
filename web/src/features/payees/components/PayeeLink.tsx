import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { cx } from '@/ui/cx'
import { openedSearch } from '@/ui/sheetRoute'
import { useCurrentPage } from '../hooks/useCurrentPage'

interface PayeeLinkProps {
  payeeKey: string
  name: string
  decorative?: boolean
  className?: string
  children: ReactNode
}

export function PayeeLink({ payeeKey, name, decorative = false, className, children }: PayeeLinkProps) {
  const page = useCurrentPage()
  return (
    <Link
      from={page}
      to="."
      search={(previous) => openedSearch(previous, 'payee', payeeKey)}
      resetScroll={false}
      aria-label={decorative ? undefined : `Everything with ${name}`}
      aria-hidden={decorative || undefined}
      tabIndex={decorative ? -1 : undefined}
      className={cx('rounded-md outline-none transition-opacity hover:opacity-75 focus-visible:ring-2 focus-visible:ring-ink/20', className)}
    >
      {children}
    </Link>
  )
}

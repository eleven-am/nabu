import type { ReactNode } from 'react'
import { cx } from './cx'

export function UpdatingRegion({ label, updating, className, children }: { label: string; updating: boolean; className?: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} aria-busy={updating} className={cx('transition-opacity duration-200', updating && 'opacity-60', className)}>
      {children}
    </div>
  )
}

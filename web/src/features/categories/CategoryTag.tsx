import { cx } from '@/ui/cx'
import type { CategoryLabel } from './catalogue'

export function CategoryTag({ label, className }: { label: CategoryLabel; className?: string }) {
  return (
    <span className={cx('inline-flex min-w-0 items-baseline gap-2', className)}>
      <span aria-hidden className="size-1.5 shrink-0 self-center rounded-full" style={{ background: label.color }} />
      <span className="truncate">{label.name}</span>
    </span>
  )
}

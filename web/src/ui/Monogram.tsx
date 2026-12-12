import { cx } from './cx'

function initialOf(name: string) {
  const letter = name.trim().match(/[\p{L}\p{N}]/u)?.[0] ?? '·'
  return letter.toUpperCase()
}

export function Monogram({ name, color, size = 'row' }: { name: string; color: string; size?: 'row' | 'large' }) {
  return (
    <span
      aria-hidden
      className={cx('inline-flex shrink-0 items-center justify-center rounded-full font-medium', size === 'large' ? 'size-12 text-[18px]' : 'size-8 text-[13px]')}
      style={{ color, background: `color-mix(in oklab, ${color} 16%, transparent)` }}
    >
      {initialOf(name)}
    </span>
  )
}

import type { ButtonHTMLAttributes } from 'react'
import { cx } from './cx'

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  tone?: 'primary' | 'line' | 'text' | 'danger'
  busy?: boolean
}

export function Button({ tone = 'line', busy, type = 'button', className, children, disabled, ...rest }: ButtonProps) {
  const pill = tone === 'primary' || tone === 'line'
  return (
    <button
      {...rest}
      type={type}
      disabled={disabled || busy}
      className={cx(
        'inline-flex items-center gap-2 text-[13px] transition-[background,color,border,opacity] duration-200 disabled:cursor-not-allowed disabled:opacity-40',
        pill && 'h-9 justify-center rounded-full px-4 font-medium',
        tone === 'primary' && 'bg-ink text-paper hover:opacity-85',
        tone === 'line' && 'border border-line-strong text-ink hover:border-ink/40',
        tone === 'text' && 'text-ink-3 hover:text-ink',
        tone === 'danger' && 'text-accent hover:opacity-75',
        className,
      )}
    >
      {busy ? <span className="size-3 animate-spin rounded-full border border-current border-t-transparent" aria-hidden /> : null}
      {children}
    </button>
  )
}

import type { InputHTMLAttributes, ReactNode, SelectHTMLAttributes, TextareaHTMLAttributes } from 'react'
import { cx } from './cx'

const control =
  'w-full rounded-none border-0 border-b border-line-strong bg-transparent px-0 py-2 text-[15px] text-ink outline-none transition-colors placeholder:text-ink-3 focus:border-ink'

export function Field({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="block">
      <span className="eyebrow">{label}</span>
      <span className="mt-1 block">{children}</span>
      {hint ? <span className="mt-1.5 block text-[12px] text-ink-3">{hint}</span> : null}
    </label>
  )
}

export function FormError({ message, className }: { message: string | null; className?: string }) {
  if (message === null) return null
  return (
    <p role="alert" className={cx('text-[13px] text-accent', className)}>
      {message}
    </p>
  )
}

export function TextInput({ className, ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  return <input {...rest} className={cx(control, className)} />
}

export function TextArea({ className, ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...rest} className={cx(control, 'min-h-28 resize-y font-mono text-[12px]', className)} />
}

export function Select({ className, children, ...rest }: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select {...rest} className={cx(control, 'cursor-pointer appearance-none pr-6', className)}>
      {children}
    </select>
  )
}

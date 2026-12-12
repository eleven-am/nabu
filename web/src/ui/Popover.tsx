import type { ReactNode } from 'react'
import { cx } from './cx'
import { useFocusTrap } from './hooks/useFocusTrap'

interface PopoverProps {
  label: string
  open: boolean
  onClose: () => void
  className: string
  children: ReactNode
}

export function Popover({ label, open, onClose, className, children }: PopoverProps) {
  const { holdFocus, onKeyDown } = useFocusTrap(onClose)
  if (!open) return null
  return (
    <>
      <button type="button" tabIndex={-1} aria-label={`Close ${label.toLowerCase()}`} onClick={onClose} className="fixed inset-0 z-30 cursor-default" />
      <div ref={holdFocus} role="dialog" aria-label={label} tabIndex={-1} onKeyDown={onKeyDown} className={cx('rise z-40 outline-none', className)}>
        {children}
      </div>
    </>
  )
}

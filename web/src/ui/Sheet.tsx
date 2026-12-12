import type { ReactNode } from 'react'
import { Button } from './Button'
import { cx } from './cx'
import { useModalSheet } from './hooks/useModalSheet'

interface SheetProps {
  title: string
  open: boolean
  onClose: () => void
  heading?: boolean
  dismissible?: boolean
  children: ReactNode
}

export function Sheet({ title, open, onClose, heading = false, dismissible = true, children }: SheetProps) {
  const { closing, requestClose, onAnimationEnd, holdFocus, onKeyDown } = useModalSheet(open, onClose, dismissible)
  if (!open) return null
  return (
    <div className="fixed inset-0 z-50" role="presentation">
      <button type="button" tabIndex={-1} aria-hidden className={cx('absolute inset-0 cursor-default bg-paper/70 backdrop-blur-[2px]', closing ? 'fade-out' : 'fade-in')} onClick={requestClose} />
      <section
        ref={holdFocus}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        onKeyDown={onKeyDown}
        onAnimationEnd={onAnimationEnd}
        className={cx(
          'absolute inset-x-0 bottom-0 max-h-[90dvh] overflow-y-auto overscroll-contain rounded-t-[28px] border-t border-line bg-surface px-6 pb-[max(2rem,env(safe-area-inset-bottom))] pt-3',
          'md:inset-y-0 md:left-auto md:right-0 md:max-h-none md:w-[440px] md:rounded-none md:border-l md:border-t-0 md:px-9 md:pt-9',
          'outline-none',
          closing ? 'sheet-out' : 'sheet-in',
        )}
      >
        <div aria-hidden className="mx-auto mb-5 h-1 w-9 rounded-full bg-ink/15 md:hidden" />
        <div className={cx('flex items-start gap-4 md:mb-6', heading ? 'justify-between' : 'justify-end')}>
          {heading ? <h2 className="text-[20px] font-normal leading-tight tracking-[-0.02em]">{title}</h2> : null}
          <Button tone="text" onClick={requestClose} disabled={!dismissible} className="hidden md:inline-flex">
            Close
          </Button>
        </div>
        <div className={heading ? 'mt-6 md:mt-0' : ''}>{children}</div>
      </section>
    </div>
  )
}

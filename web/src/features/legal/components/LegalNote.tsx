import { TextLink } from '@/ui/TextLink'
import { cx } from '@/ui/cx'

export function LegalNote({ className }: { className?: string }) {
  return (
    <p className={cx('text-[13px] text-ink-3', className)}>
      <TextLink to="/terms">Terms</TextLink>
      {' · '}
      <TextLink to="/privacy">Privacy</TextLink>
    </p>
  )
}

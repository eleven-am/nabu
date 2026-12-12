import { cx } from './cx'

export function Switch({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled?: boolean; onChange: (checked: boolean) => void }) {
  return (
    <label className="flex items-center justify-between gap-4 py-3 text-[14px] text-ink-2">
      {label}
      <button
        type="button"
        role="switch"
        aria-label={label}
        aria-checked={checked}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={cx('relative h-5 w-9 shrink-0 rounded-full transition-colors disabled:opacity-40', checked ? 'bg-accent' : 'bg-ink/20')}
      >
        <span aria-hidden className={cx('absolute left-0.5 top-0.5 size-4 rounded-full bg-paper transition-transform', checked && 'translate-x-4')} />
      </button>
    </label>
  )
}

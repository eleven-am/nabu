import { cx } from '@/ui/cx'
import type { CategoryOption } from './catalogue'
import { CategoryTag } from './CategoryTag'

interface CategoryPickerProps {
  label: string
  options: CategoryOption[]
  disabled: boolean
  onPick: (option: CategoryOption) => void
}

export function CategoryPicker({ label, options, disabled, onPick }: CategoryPickerProps) {
  return (
    <div role="group" aria-label={label} className="grid grid-cols-2 gap-0.5">
      {options.map((option) => (
        <button
          key={option.id}
          type="button"
          aria-pressed={option.current}
          disabled={disabled}
          onClick={() => onPick(option)}
          className={cx('rounded-xl px-3 py-2.5 text-left text-[13px] transition-colors disabled:opacity-40', option.current ? 'bg-ink/[0.07] text-ink' : 'text-ink-2 hover:bg-ink/[0.03] hover:text-ink')}
        >
          <CategoryTag label={option} />
        </button>
      ))}
    </div>
  )
}

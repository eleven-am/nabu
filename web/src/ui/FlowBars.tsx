import { cx } from './cx'
import { ChartTip, chartTipAlign, type ChartTipContent } from './ChartTip'

export interface FlowColumn {
  key: string
  label: string
  inflow: number
  outflow: number
  moved?: number
  active: boolean
  tip?: ChartTipContent
}

export function FlowBars({ columns, height = 180, onSelect }: { columns: FlowColumn[]; height?: number; onSelect?: (key: string) => void }) {
  const peak = Math.max(1, ...columns.flatMap((column) => [column.inflow, column.outflow, column.moved ?? 0]))
  return (
    <div className={cx('flex items-end', columns.length > 20 ? 'gap-[2px]' : 'gap-3')} style={{ height: height + 28 }}>
      {columns.map((column, index) => (
        <button
          key={column.key}
          type="button"
          onClick={onSelect ? () => onSelect(column.key) : undefined}
          className={cx('group relative flex flex-1 cursor-pointer flex-col items-center gap-2 outline-none', !onSelect && 'cursor-default')}
          aria-pressed={column.active}
          aria-label={column.label}
        >
          <span className="flex w-full items-end justify-center gap-[3px]" style={{ height }}>
            <span
              className={cx('rise w-[38%] max-w-3 rounded-t-[2px] transition-colors', column.active ? 'bg-inflow' : 'bg-inflow/35 group-hover:bg-inflow/60')}
              style={{ height: `${(column.inflow / peak) * 100}%`, animationDelay: `${index * 30}ms` }}
            />
            <span
              className={cx('rise w-[38%] max-w-3 rounded-t-[2px] transition-colors', column.active ? 'bg-ink' : 'bg-ink/20 group-hover:bg-ink/40')}
              style={{ height: `${(column.outflow / peak) * 100}%`, animationDelay: `${index * 30 + 15}ms` }}
            />
            {column.moved === undefined ? null : (
              <span
                className={cx('rise w-[38%] max-w-3 rounded-t-[2px] transition-colors', column.active ? 'bg-accent' : 'bg-accent/35 group-hover:bg-accent/60')}
                style={{ height: `${(column.moved / peak) * 100}%`, animationDelay: `${index * 30 + 30}ms` }}
              />
            )}
          </span>
          <span className={cx('text-[11px] transition-colors', column.active ? 'text-ink' : 'text-ink-3 group-hover:text-ink-2', columns.length > 20 && index % 7 !== 0 && 'invisible')}>{column.label}</span>
          {column.tip ? <ChartTip tip={column.tip} align={chartTipAlign(index, columns.length)} /> : null}
        </button>
      ))}
    </div>
  )
}

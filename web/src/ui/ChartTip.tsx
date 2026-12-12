import { cx } from './cx'

export interface ChartTipContent {
  title: string
  rows: { label: string; value: string }[]
}

export type ChartTipAlign = 'start' | 'center' | 'end'

const placement: Record<ChartTipAlign, string> = {
  start: 'left-0',
  center: 'left-1/2 -translate-x-1/2',
  end: 'right-0',
}

export function chartTipAlign(index: number, count: number): ChartTipAlign {
  if (index < count * 0.15) return 'start'
  if (index >= count * 0.85) return 'end'
  return 'center'
}

export function ChartTip({ tip, align = 'center' }: { tip: ChartTipContent; align?: ChartTipAlign }) {
  return (
    <span role="tooltip" className={cx('pointer-events-none absolute bottom-full z-10 mb-2 hidden min-w-40 rounded-lg border border-line bg-surface px-3 py-2 text-left text-[12px] leading-relaxed group-hover:block group-focus-visible:block', placement[align])}>
      <span className="block whitespace-nowrap text-ink-2">{tip.title}</span>
      {tip.rows.map((row) => (
        <span key={row.label} className="flex justify-between gap-6 whitespace-nowrap">
          <span className="text-ink-3">{row.label}</span>
          <span className="tabular-nums text-ink">{row.value}</span>
        </span>
      ))}
    </span>
  )
}

export function ChartTipRail({ tips }: { tips: ChartTipContent[] }) {
  const band = tips.length > 1 ? 100 / (tips.length - 1) : 100
  return (
    <>
      {tips.map((tip, index) => (
        <span key={tip.title} className="group absolute inset-y-0" style={{ left: `${Math.max(0, (index - 0.5) * band)}%`, width: `${index === 0 || index === tips.length - 1 ? band / 2 : band}%` }}>
          <span aria-hidden className="absolute inset-y-0 hidden w-px bg-ink/20 group-hover:block" style={{ left: index === 0 ? 0 : index === tips.length - 1 ? '100%' : '50%' }} />
          <ChartTip tip={tip} align={chartTipAlign(index, tips.length)} />
        </span>
      ))}
    </>
  )
}

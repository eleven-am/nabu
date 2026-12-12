import { useId } from 'react'
import type { DecimalString } from '@/lib/contract/types'
import { extentOf, smoothPath, toPixels } from '@/lib/money/chartScale'
import { ChartTipRail, type ChartTipContent } from './ChartTip'
import { cx } from './cx'

interface LineArtProps {
  values: DecimalString[]
  width: number
  height: number
  tone?: 'ink' | 'accent' | 'inflow'
  fill?: boolean
  tips?: ChartTipContent[]
  className?: string
}

export function LineArt({ values, width, height, tone = 'ink', fill = true, tips, className }: LineArtProps) {
  const gradient = useId()
  if (values.length < 2) return <svg width={width} height={height} className={className} aria-hidden />
  const points = toPixels(values, extentOf(values), width, height, 3)
  const path = smoothPath(points)
  const last = points.at(-1)
  const first = points[0]
  const stroke = tone === 'accent' ? 'var(--accent)' : tone === 'inflow' ? 'var(--inflow)' : 'var(--ink)'
  const art = (
    <svg width="100%" viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" className={cx('overflow-visible', className)} aria-hidden>
      <defs>
        <linearGradient id={gradient} x1="0" x2="0" y1="0" y2="1">
          <stop offset="0%" stopColor={stroke} stopOpacity="0.14" />
          <stop offset="100%" stopColor={stroke} stopOpacity="0" />
        </linearGradient>
      </defs>
      {fill && first && last ? <path d={`${path} L${last[0]},${height} L${first[0]},${height} Z`} fill={`url(#${gradient})`} className="rise" /> : null}
      <path d={path} fill="none" stroke={stroke} strokeWidth="1.1" pathLength={1} className="draw" strokeLinecap="round" />
    </svg>
  )
  if (!tips) return art
  return (
    <div className="relative h-full">
      {art}
      <ChartTipRail tips={tips} />
    </div>
  )
}

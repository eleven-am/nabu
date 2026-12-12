import type { DecimalString } from '@/lib/contract/types'

export interface Extent {
  min: number
  max: number
}

export function toPlotValue(value: DecimalString): number {
  return Number(value)
}

export function extentOf(values: DecimalString[]): Extent {
  if (values.length === 0) return { min: 0, max: 1 }
  let min = Infinity
  let max = -Infinity
  for (const value of values) {
    const plotted = toPlotValue(value)
    if (plotted < min) min = plotted
    if (plotted > max) max = plotted
  }
  return min === max ? { min: min - 1, max: max + 1 } : { min, max }
}

export function toPixels(values: DecimalString[], extent: Extent, width: number, height: number, inset = 2): [number, number][] {
  const span = extent.max - extent.min
  const step = values.length > 1 ? (width - inset * 2) / (values.length - 1) : 0
  return values.map((value, index) => [inset + index * step, inset + (height - inset * 2) * (1 - (toPlotValue(value) - extent.min) / span)])
}

export function smoothPath(points: [number, number][]): string {
  if (points.length === 0) return ''
  const [first] = points
  if (!first) return ''
  let path = `M${first[0].toFixed(2)},${first[1].toFixed(2)}`
  for (let index = 1; index < points.length; index += 1) {
    const previous = points[index - 1]
    const current = points[index]
    if (!previous || !current) continue
    const control = (current[0] - previous[0]) / 2
    path += ` C${(previous[0] + control).toFixed(2)},${previous[1].toFixed(2)} ${(current[0] - control).toFixed(2)},${current[1].toFixed(2)} ${current[0].toFixed(2)},${current[1].toFixed(2)}`
  }
  return path
}

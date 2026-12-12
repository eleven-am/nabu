import { useReducedMotion } from '@/ui/motion/reducedMotion'

const lineCount = 34
const accentLine = 19
const tideFrames = 12
const tideSeconds = 18
const tideStaggerSeconds = 0.35
const fullTurn = Math.PI * 2

function tidePath(index: number, turn: number) {
  const y = 180 + index * 16
  const swell = 1 + 0.22 * Math.sin(turn + index / 6)
  const amplitude = (10 + Math.sin(index / 4) * 26) * swell
  const phase = index * 0.38
  let path = `M -20 ${y}`
  for (let x = -20; x <= 820; x += 20) {
    const wave = Math.sin(x / 120 + phase + turn) * amplitude + Math.sin(x / 47 + phase * 1.7 + turn * 2) * (amplitude / 5)
    path += ` L ${x} ${(y + wave).toFixed(1)}`
  }
  return path
}

const tides = Array.from({ length: lineCount }, (_, index) => {
  const frames = Array.from({ length: tideFrames + 1 }, (_, frame) => tidePath(index, (frame / tideFrames) * fullTurn))
  return { index, still: frames[0], motion: frames.join(';') }
})

export function Horizon() {
  const reducedMotion = useReducedMotion()
  return (
    <svg className="absolute inset-0 h-full w-full" viewBox="0 0 800 900" preserveAspectRatio="xMidYMid slice" aria-hidden>
      {tides.map(({ index, still, motion }) => (
        <path
          key={index}
          d={still}
          fill="none"
          stroke={index === accentLine ? 'var(--accent)' : 'var(--ink)'}
          strokeOpacity={index === accentLine ? 0.9 : 0.06 + (index / lineCount) * 0.16}
          strokeWidth={index === accentLine ? 1.4 : 1}
          pathLength={1}
          className="draw"
          style={{ animationDelay: `${index * 35}ms` }}
        >
          {reducedMotion ? null : <animate attributeName="d" values={motion} dur={`${tideSeconds}s`} begin={`${-index * tideStaggerSeconds}s`} repeatCount="indefinite" />}
        </path>
      ))}
    </svg>
  )
}

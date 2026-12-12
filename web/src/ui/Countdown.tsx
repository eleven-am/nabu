import { useCountdown } from './hooks/useCountdown'

export function Countdown({ until, doneLabel }: { until: string | null; doneLabel: string }) {
  const countdown = useCountdown(until)
  return <span className="figures">{countdown.done ? doneLabel : countdown.label}</span>
}

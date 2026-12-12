import type { ReactNode } from 'react'
import type { DataFailure } from '@/lib/data/operations'
import { failureText } from '@/lib/announce/failureText'
import { cx } from './cx'

export type ViewState<T> =
  | { state: 'loading' }
  | { state: 'empty' }
  | { state: 'error'; failure: DataFailure }
  | { state: 'unauthorized' }
  | ({ state: 'ready'; refreshFailure?: DataFailure; updating?: boolean } & T)

export function readinessOf(views: ViewState<object>[]): { refreshFailure?: DataFailure; updating?: boolean } {
  const ready = views.flatMap((view) => (view.state === 'ready' ? [view] : []))
  const refreshFailure = ready.flatMap((view) => (view.refreshFailure ? [view.refreshFailure] : [])).at(0)
  const updating = ready.some((view) => view.updating === true)
  return { ...(refreshFailure ? { refreshFailure } : {}), ...(updating ? { updating } : {}) }
}

interface StateViewProps<T> {
  view: ViewState<T>
  empty: ReactNode
  skeleton?: ReactNode
  compact?: boolean
  children: (ready: T) => ReactNode
}

export function StateView<T>({ view, empty, skeleton, compact = false, children }: StateViewProps<T>) {
  const frame = compact ? 'py-3 text-[13px]' : 'rise py-16 text-center text-[13px]'
  if (view.state === 'loading') return <>{skeleton ?? <Skeleton lines={compact ? 1 : 4} />}</>
  if (view.state === 'empty') return empty === null ? null : <div className={cx(frame, 'text-ink-2')}>{empty}</div>
  if (view.state === 'unauthorized') return <div className={cx(frame, 'text-ink-2')}>Your session ended. Sign in again to continue.</div>
  if (view.state === 'error') return <div className={cx(frame, 'text-accent')}>{failureText(view.failure)}</div>
  return (
    <>
      {view.refreshFailure ? (
        <p role="status" className="mb-4 text-[12px] text-accent">
          Could not load everything. {failureText(view.refreshFailure)}
        </p>
      ) : null}
      {children(view as T)}
    </>
  )
}

export function Skeleton({ lines = 3, tall }: { lines?: number; tall?: boolean }) {
  return (
    <div className="space-y-3" aria-busy="true" aria-label="Loading">
      {Array.from({ length: lines }, (_, index) => (
        <div key={index} className={tall ? 'h-24 animate-pulse rounded-md bg-ink/[0.04]' : 'h-4 animate-pulse rounded bg-ink/[0.05]'} style={{ width: tall ? '100%' : `${92 - index * 11}%` }} />
      ))}
    </div>
  )
}

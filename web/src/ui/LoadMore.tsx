import { useWhenVisible } from './hooks/useWhenVisible'

export function LoadMore({ hasMore, loading, onLoad, endLabel }: { hasMore: boolean; loading: boolean; onLoad: () => void; endLabel: string }) {
  const ref = useWhenVisible(onLoad, hasMore && !loading)
  const label = loading ? 'Loading…' : hasMore ? '' : endLabel
  return (
    <div ref={ref} className={label === '' ? 'h-px' : 'py-8 text-center text-[12px] text-ink-3'} aria-live="polite">
      {label}
    </div>
  )
}

export function Pending() {
  return (
    <div className="flex min-h-dvh items-center justify-center" aria-busy="true" aria-label="Loading">
      <span className="animate-pulse text-[19px] font-medium tracking-[-0.04em] text-ink-3">nabu</span>
    </div>
  )
}

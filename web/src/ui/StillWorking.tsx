export function StillWorking({ stalled }: { stalled: boolean }) {
  if (!stalled) return null
  return (
    <p role="status" className="mt-4 text-[13px] text-ink-3">
      Still working…
    </p>
  )
}

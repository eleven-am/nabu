import { Button } from '@/ui/Button'
import type { PickPrompt as Prompt } from '../hooks/useEventChooser'

export function PickPrompt({ prompt, busy }: { prompt: Prompt | null; busy: boolean }) {
  if (prompt === null) return null
  return (
    <div role="status" className="rise sticky top-3 z-10 mb-6 flex items-center justify-between gap-4 rounded-2xl border border-line-strong bg-paper px-5 py-3">
      <p className="text-[14px] text-ink">{busy ? 'Saving…' : prompt.text}</p>
      <Button tone="text" onClick={prompt.cancel} disabled={busy} className="shrink-0">
        Cancel
      </Button>
    </div>
  )
}

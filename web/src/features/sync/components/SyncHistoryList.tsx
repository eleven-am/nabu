import { cx } from '@/ui/cx'
import type { SyncEntryView } from '../data/mappers'

const dotTone = (status: SyncEntryView['status']) => (status === 'succeeded' ? 'bg-ink-3' : status === 'running' || status === 'queued' ? 'bg-inflow' : 'bg-accent')

export function SyncHistoryList({ entries }: { entries: SyncEntryView[] }) {
  return (
    <ul>
      {entries.map((entry) => (
        <li key={entry.id} className="flex items-center gap-3 py-2 text-[13px]">
          <span aria-hidden className={cx('size-1.5 shrink-0 rounded-full', dotTone(entry.status))} />
          <span className="min-w-32 shrink-0 text-ink-2">{entry.when}</span>
          <span className="min-w-0 flex-1 truncate text-ink-3">
            {entry.manual ? 'You · ' : ''}
            {entry.summary}
          </span>
        </li>
      ))}
    </ul>
  )
}

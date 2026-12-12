import { Button } from '@/ui/Button'
import { Countdown } from '@/ui/Countdown'
import { StateView } from '@/ui/StateView'
import { cx } from '@/ui/cx'
import type { Uuid } from '@/lib/contract/types'
import type { SyncAvailabilityView } from '../data/mappers'
import { useSyncViewModel } from '../hooks/useSyncViewModel'

interface AvailabilityProps {
  availability: SyncAvailabilityView
  compact: boolean
  syncing: boolean
  onSync: () => void
}

function Availability({ availability, compact, syncing, onSync }: AvailabilityProps) {
  if (availability.kind === 'waiting') {
    return (
      <span>
        {availability.sentence} <Countdown until={availability.until} doneLabel="a moment" />
      </span>
    )
  }
  if (availability.kind === 'unavailable') return <span>{availability.sentence}</span>
  return (
    <Button tone={compact ? 'text' : 'primary'} busy={syncing} onClick={onSync}>
      Sync now
    </Button>
  )
}

export function SyncStatus({ compact = false, bankSessionId }: { compact?: boolean; bankSessionId?: Uuid }) {
  const view = useSyncViewModel(bankSessionId)
  if (compact && view.bankingMissing) return null
  return (
    <StateView view={view.status} empty={null} skeleton={<span />} compact>
      {(status) => (
        <div className={cx('rise flex flex-wrap items-center', compact ? 'gap-x-2 text-[13px] text-ink-3' : 'justify-between gap-4 text-[14px] text-ink-2')}>
          <span>{status.last}</span>
          {compact ? <span aria-hidden>·</span> : null}
          <span className={compact ? undefined : 'text-[13px] text-ink-3'}>
            <Availability availability={status.availability} compact={compact} syncing={view.syncing} onSync={() => void view.syncNow()} />
          </span>
        </div>
      )}
    </StateView>
  )
}

import type { Uuid } from '@/lib/contract/types'
import { Button } from '@/ui/Button'
import { LoadMore } from '@/ui/LoadMore'
import { Section } from '@/ui/PageHeader'
import { Skeleton, StateView } from '@/ui/StateView'
import { useTabMembershipViewModel } from '../hooks/useTabMembershipViewModel'
import { TabNameForm } from './TabNameForm'

export function TabMembership({ eventId }: { eventId: Uuid }) {
  const view = useTabMembershipViewModel(eventId)
  return (
    <Section title="Tabs" className="mt-10">
      <StateView view={view.options} empty={<p className="text-[13px] text-ink-3">No tabs yet.</p>} skeleton={<Skeleton lines={2} />} compact>
        {({ tabs }) => (
          <ul className="divide-y divide-line border-y border-line">
            {tabs.map((tab) => (
              <li key={tab.id} className="flex items-center justify-between gap-4 py-3">
                <span className="min-w-0 truncate text-[14px] text-ink">{tab.name}</span>
                <Button tone="text" className={tab.added ? 'text-accent' : undefined} disabled={view.busy} aria-label={`${tab.added ? 'Remove from' : 'Add to'} ${tab.name}`} onClick={() => void view.toggle(tab.id, tab.name, tab.added)}>
                  {tab.added ? '✓ Added' : 'Add'}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </StateView>
      <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel="" />
      <div className="mt-4">
        {view.draft === null ? (
          <Button tone="text" onClick={view.startNew}>
            New tab…
          </Button>
        ) : (
          <TabNameForm label="New tab" value={view.draft} failure={view.failure} busy={view.busy} onChange={view.editDraft} onSubmit={() => void view.submitNew()} onCancel={view.cancelNew} />
        )}
      </div>
    </Section>
  )
}

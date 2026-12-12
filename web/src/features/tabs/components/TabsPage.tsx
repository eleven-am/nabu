import { Link } from '@tanstack/react-router'
import { Button } from '@/ui/Button'
import { LoadMore } from '@/ui/LoadMore'
import { PageHeader } from '@/ui/PageHeader'
import { Skeleton, StateView } from '@/ui/StateView'
import { useTabsViewModel } from '../hooks/useTabsViewModel'
import { SpentTotals } from './SpentTotals'
import { TabNameForm } from './TabNameForm'

export function TabsPage() {
  const view = useTabsViewModel()
  return (
    <div>
      <PageHeader title="Tabs">
        {view.draft === null ? (
          <Button tone="primary" onClick={view.startNew}>
            New tab
          </Button>
        ) : null}
      </PageHeader>
      <p className="rise -mt-8 mb-10 text-[13px] text-ink-3 md:-mt-12">Your own groups of transactions</p>
      {view.draft !== null ? (
        <div className="rise mb-10 max-w-md">
          <TabNameForm label="New tab" value={view.draft} failure={view.failure} busy={view.creating} onChange={view.editDraft} onSubmit={() => void view.submitNew()} onCancel={view.cancelNew} />
        </div>
      ) : null}
      <StateView view={view.view} empty="No tabs yet. Start one to keep a trip or a project together." skeleton={<Skeleton lines={6} />}>
        {({ tabs }) => (
          <>
            <ul className="divide-y divide-line border-y border-line">
              {tabs.map((tab) => (
                <li key={tab.id}>
                  <Link to="/tabs/$tabId" params={{ tabId: tab.id }} className="flex items-center justify-between gap-4 py-4 transition-colors hover:text-ink">
                    <span className="min-w-0">
                      <span className="block truncate text-[15px] text-ink">{tab.name}</span>
                      <span className="mt-0.5 block text-[12px] text-ink-3">{tab.summary}</span>
                    </span>
                    <SpentTotals spent={tab.spent} />
                  </Link>
                </li>
              ))}
            </ul>
            <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel="" />
          </>
        )}
      </StateView>
    </div>
  )
}

import { DownloadLink } from '@/ui/DownloadLink'
import { PageHeader } from '@/ui/PageHeader'
import { TextLink } from '@/ui/TextLink'
import { LoadMore } from '@/ui/LoadMore'
import { Skeleton, StateView } from '@/ui/StateView'
import { UpdatingRegion } from '@/ui/UpdatingRegion'
import { SimilarPayeesOffer } from '@/features/categories/SimilarPayeesOffer'
import { useTransactionsViewModel } from '../hooks/useTransactionsViewModel'
import { FilterBar } from './FilterBar'
import { LedgerMonths } from './LedgerMonths'
import { PickPrompt } from './PickPrompt'

export function TransactionsPage() {
  const view = useTransactionsViewModel()
  return (
    <div>
      <PageHeader title="Transactions">
        {view.reviewable ? (
          <TextLink to="/review">Review by payee</TextLink>
        ) : null}
        <DownloadLink href={view.statementUrl}>Download statement</DownloadLink>
      </PageHeader>
      <SimilarPayeesOffer />
      <PickPrompt prompt={view.prompt} busy={view.picking} />
      <FilterBar
        search={view.search}
        query={view.query}
        searching={view.searching}
        onSearch={view.setQuery}
        accounts={view.accounts}
        categories={view.categories}
        filterCount={view.filterCount}
        chips={view.chips}
        panelOpen={view.panelOpen}
        onTogglePanel={view.togglePanel}
        onChange={view.setFilter}
        onClear={view.clearFilters}
        onRemove={view.removeFilter}
      />
      <StateView view={view.months} empty="Nothing matches." skeleton={<Skeleton lines={10} />}>
        {(ready) => (
          <UpdatingRegion label="Transactions" updating={view.updating} className="space-y-14">
            <LedgerMonths months={ready.months} onOpen={view.openSheet} />
            <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel={view.endLabel} />
          </UpdatingRegion>
        )}
      </StateView>
    </div>
  )
}

import { Button } from '@/ui/Button'
import { ConfirmAction } from '@/ui/ConfirmAction'
import { DownloadLink } from '@/ui/DownloadLink'
import { FormError, TextInput } from '@/ui/Field'
import { LoadMore } from '@/ui/LoadMore'
import { PageHeader } from '@/ui/PageHeader'
import { Skeleton, StateView } from '@/ui/StateView'
import { TextLink } from '@/ui/TextLink'
import { LedgerMonths } from '@/features/transactions/components/LedgerMonths'
import { useTabViewModel } from '../hooks/useTabViewModel'
import { countText } from '../data/mappers'
import { SpentTotals } from './SpentTotals'

export function TabPage() {
  const view = useTabViewModel()
  return (
    <div>
      <TextLink to="/tabs" className="rise mb-6 inline-block">
        All tabs
      </TextLink>
      <StateView view={view.detail} empty="This tab no longer exists." skeleton={<Skeleton lines={8} />}>
        {({ tab }) => (
          <>
            <PageHeader title={tab.name}>{tab.printable ? <DownloadLink href={view.documentUrl}>Download PDF</DownloadLink> : null}</PageHeader>
            <div className="rise -mt-8 mb-10 space-y-1 md:-mt-12">
              {tab.note ? <p className="max-w-2xl text-[14px] text-ink-2">{tab.note}</p> : null}
              <p className="text-[13px] text-ink-3">{tab.span}</p>
            </div>

            {view.draft !== null ? (
              <form
                aria-label={`Rename ${tab.name}`}
                className="rise mb-10 max-w-md space-y-3"
                onSubmit={(event) => {
                  event.preventDefault()
                  void view.saveDraft()
                }}
              >
                <TextInput value={view.draft.name} onChange={(event) => view.editDraft({ name: event.target.value })} aria-label="Tab name" maxLength={80} autoFocus />
                <TextInput value={view.draft.note} onChange={(event) => view.editDraft({ note: event.target.value })} aria-label="Note" placeholder="A note, if you like" maxLength={280} />
                <FormError message={view.failure} />
                <div className="flex gap-3">
                  <Button tone="line" type="submit" busy={view.saving} disabled={view.draft.name.trim() === ''}>
                    Save
                  </Button>
                  <Button tone="text" disabled={view.saving} onClick={view.cancelEditing}>
                    Cancel
                  </Button>
                </div>
              </form>
            ) : null}

            <dl className="rise mb-10 flex flex-wrap gap-x-14 gap-y-6">
              <div>
                <dt className="text-[13px] text-ink-3">Spent</dt>
                <dd className="mt-2">
                  <SpentTotals spent={tab.spent} />
                </dd>
              </div>
              <div>
                <dt className="text-[13px] text-ink-3">Transactions</dt>
                <dd className="figures mt-2 text-[14px]">{tab.count}</dd>
              </div>
              <div>
                <dt className="text-[13px] text-ink-3">Days</dt>
                <dd className="figures mt-2 text-[14px]">{tab.days}</dd>
              </div>
            </dl>

            <div className="mb-8 flex flex-wrap items-baseline gap-x-5 gap-y-2">
              <Button tone="text" onClick={view.addTransactions}>
                Add transactions
              </Button>
              {view.draft === null ? (
                <Button tone="text" onClick={view.startEditing}>
                  Rename
                </Button>
              ) : null}
              <ConfirmAction action="Delete" subject={tab.name} question={`Delete ${tab.name}? Its ${countText(tab.count)} stay in your accounts.`} onConfirm={() => void view.deleteTab()} />
            </div>

            <StateView view={view.months} empty="No transactions in this tab yet. Add some from a date range, or from any transaction." skeleton={<Skeleton lines={6} />}>
              {({ months }) => (
                <div className="space-y-14">
                  <LedgerMonths months={months} onOpen={view.openTransaction} />
                  <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel="" />
                </div>
              )}
            </StateView>
          </>
        )}
      </StateView>
    </div>
  )
}

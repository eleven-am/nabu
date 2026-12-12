import { PageHeader, Section } from '@/ui/PageHeader'
import { SearchBar } from '@/ui/SearchBar'
import { Money } from '@/ui/Money'
import { Button } from '@/ui/Button'
import { Skeleton, StateView } from '@/ui/StateView'
import { LoadMore } from '@/ui/LoadMore'
import type { CurrencyTotal, Uuid } from '@/lib/contract/types'
import { LedgerRow } from '@/features/transactions/components/LedgerRow'
import { UpcomingBillsSummary } from './UpcomingBillsSummary'
import { PriceChange } from './PriceChange'
import { Segmented } from '@/ui/Segmented'
import { recurringFilterOptions, type SeriesView, type SummaryLineView } from '../data/mappers'
import { useRecurringViewModel } from '../hooks/useRecurringViewModel'

export function RecurringPage() {
  const { view, hasMore, loadingMore, loadMore, query, setQuery, show, setShow, notRecurring, bringBack, showHistory, busy } = useRecurringViewModel()
  return (
    <div>
      <PageHeader title="Recurring" />
      <div className="rise mb-8">
        <UpcomingBillsSummary />
      </div>
      <SearchBar value={query} onChange={setQuery} placeholder="Search recurring" />
      <StateView view={view} empty="Nothing repeats yet. Mark a transaction as recurring, or give it a few months." skeleton={<Skeleton lines={8} />}>
        {(ready) => (
          <>
            {ready.searching ? (
              <>
                <p className="rise mb-10 text-[14px] text-ink-2">{ready.matched + ready.hiddenCount === 0 ? 'Nothing recurring matches.' : `${ready.matched} of ${ready.following} match.`}</p>
                {ready.groups.map((group) => (
                  <SeriesList key={group.kind} entries={group.entries} busy={busy} onNotRecurring={notRecurring} onShowHistory={showHistory} />
                ))}
              </>
            ) : (
              <>
                <MonthSummary summary={ready.summary} />
                <div className="rise mb-10">
                  <Segmented label="Show" options={recurringFilterOptions} value={show} onChange={setShow} />
                </div>
                {ready.groups.map((group) => (
                  <SeriesGroup key={group.kind} title={group.title} entries={group.entries} busy={busy} onNotRecurring={notRecurring} onShowHistory={showHistory} paid={group.paid} />
                ))}
              </>
            )}
            {ready.hidden.length > 0 ? (
              <Section title="Hidden" className="rise mt-16">
                <ul>
                  {ready.hidden.map((entry) => (
                    <li key={entry.id} className="flex items-center gap-3 py-2.5">
                      <span className="min-w-0 flex-1 truncate text-[14px] text-ink-3">{entry.name}</span>
                      <Button tone="text" disabled={busy} onClick={() => void bringBack(entry.id, entry.name)}>
                        Restore
                      </Button>
                    </li>
                  ))}
                </ul>
              </Section>
            ) : null}
            <LoadMore hasMore={hasMore} loading={loadingMore} onLoad={loadMore} endLabel="" />
          </>
        )}
      </StateView>
    </div>
  )
}

function Totals({ totals, muted }: { totals: CurrencyTotal[]; muted?: boolean }) {
  if (totals.length === 0) return <span className="text-ink-3">Nothing</span>
  return (
    <span className="flex flex-wrap items-baseline gap-x-4">
      {totals.map((total) => (
        <Money key={total.currency} amount={total.amount} currency={total.currency} muted={muted} />
      ))}
    </span>
  )
}

function MonthSummary({ summary }: { summary: SummaryLineView[] }) {
  return (
    <div className="rise mb-12 flex flex-wrap items-end gap-x-14 gap-y-6">
      {summary.map((line) => (
        <div key={line.kind}>
          <p className="text-[13px] text-ink-3">{line.label}</p>
          <div className="mt-2 text-[22px]">
            <Totals totals={line.totals} muted={line.muted} />
          </div>
          {line.omitted ? <p className="mt-1 text-[12px] text-ink-3">{line.omitted}</p> : null}
        </div>
      ))}
    </div>
  )
}

interface ListProps {
  entries: SeriesView[]
  busy: boolean
  onNotRecurring: (id: Uuid, name: string) => void
  onShowHistory: (id: Uuid) => void
  paid?: boolean
}

function SeriesGroup({ title, ...list }: ListProps & { title: string }) {
  if (list.entries.length === 0) return null
  return (
    <Section title={title} className="rise mb-12">
      <SeriesList {...list} />
    </Section>
  )
}

function SeriesList({ entries, busy, onNotRecurring, onShowHistory, paid = false }: ListProps) {
  return (
    <ul>
      {entries.map((entry) => (
        <LedgerRow
          key={entry.id}
          name={entry.name}
          detail={entry.markedByYou ? `${entry.line} · marked by you` : entry.line}
          amount={entry.amount}
          currency={entry.currency}
          muted={paid}
          mark={{ logoUrl: entry.logoUrl, color: entry.category.color }}
          payeeKey={entry.payeeKey}
          note={<PriceChange change={entry.priceChange} />}
          aside={
            <Button tone="text" className="md:opacity-0 md:group-hover:opacity-100 md:focus:opacity-100" disabled={busy} onClick={() => onNotRecurring(entry.id, entry.name)}>
              Not recurring
            </Button>
          }
          onOpen={() => onShowHistory(entry.id)}
          openLabel={`${entry.name} payment history`}
        />
      ))}
    </ul>
  )
}

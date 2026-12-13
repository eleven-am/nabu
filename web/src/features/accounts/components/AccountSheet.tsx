import { Sheet } from '@/ui/Sheet'
import { BankMark } from '@/ui/BankMark'
import { Button } from '@/ui/Button'
import { DownloadLink } from '@/ui/DownloadLink'
import { FlowBars } from '@/ui/FlowBars'
import { LineArt } from '@/ui/LineArt'
import { LoadMore } from '@/ui/LoadMore'
import { Segmented } from '@/ui/Segmented'
import { Skeleton, StateView, type ViewState } from '@/ui/StateView'
import { cx } from '@/ui/cx'
import type { Uuid } from '@/lib/contract/types'
import { EntityHeader } from '@/features/payees/components/EntityHeader'
import { LedgerMonths } from '@/features/transactions/components/LedgerMonths'
import { SyncStatus } from '@/features/sync/components/SyncStatus'
import { useAccountSheetTarget } from '../hooks/useAccountSheetTarget'
import { useAccountSheetViewModel } from '../hooks/useAccountSheetViewModel'
import type { FlowChart } from '../data/sheet'
import { AccessLine } from './AccessLine'

export function AccountSheet() {
  const { accountId, close } = useAccountSheetTarget()
  if (accountId === null) return null
  return <AccountDetail key={accountId} accountId={accountId} onClose={close} />
}

function FlowLegend({ hasMoves }: { hasMoves: boolean }) {
  const entries = [
    { label: 'Money in', swatch: 'bg-inflow' },
    { label: 'Money out', swatch: 'bg-ink' },
    ...(hasMoves ? [{ label: 'Between your accounts', swatch: 'bg-accent' }] : []),
  ]
  return (
    <ul className="mt-3 flex gap-4 text-[11px] text-ink-3">
      {entries.map(({ label, swatch }) => (
        <li key={label} className="flex items-center gap-1.5">
          <span aria-hidden className={`size-2 rounded-[2px] ${swatch}`} />
          {label}
        </li>
      ))}
    </ul>
  )
}

function FlowChartPanel({ view, label, empty }: { view: ViewState<FlowChart>; label: string; empty: string }) {
  return (
    <StateView view={view} empty={<p className="text-ink-3">{empty}</p>} skeleton={<Skeleton tall lines={1} />} compact>
      {({ columns, hasMoves }) => (
        <div aria-label={label}>
          <FlowBars columns={columns} height={84} />
          <FlowLegend hasMoves={hasMoves} />
        </div>
      )}
    </StateView>
  )
}

function AccountDetail({ accountId, onClose }: { accountId: Uuid; onClose: () => void }) {
  const view = useAccountSheetViewModel(accountId)
  if (view.held === null) return null
  const { account, bank } = view.held
  return (
    <Sheet title={account.name} open onClose={onClose}>
      <EntityHeader
        name={account.name}
        mark={<BankMark name={bank.name} country={bank.country} />}
        detail={
          <>
            <span>{bank.name}</span>
            <span aria-hidden>·</span>
            <span>{account.ibanTail}</span>
          </>
        }
        amount={account.balance === null ? undefined : { amount: account.balance, currency: account.currency }}
      >
        {account.balanceReported && account.balance === null ? <p className="mt-4 text-[13px] text-ink-3">No balance yet</p> : null}
        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 text-[13px]">
          <span className={cx(view.attention ? 'text-accent' : 'text-ink-3')}>
            <AccessLine access={bank.access} />
          </span>
          {view.attention ? (
            <Button tone="text" onClick={() => void view.reconnect()} disabled={view.reconnecting}>
              Reconnect
            </Button>
          ) : null}
        </div>
        <div className="mt-2">
          <SyncStatus compact bankSessionId={bank.id as Uuid} />
        </div>
      </EntityHeader>

      <div className="mt-10">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <Segmented label="Chart" options={view.charts} value={view.chart} onChange={view.showChart} />
          <Segmented label="Period" options={view.spans} value={view.span} onChange={view.showSpan} />
        </div>
        <div className="mb-3">
          <DownloadLink href={view.statementUrl}>Download statement</DownloadLink>
        </div>
        <div className="min-h-28">
          {view.chart === 'balance' ? (
            <StateView view={view.balance} empty={<p className="text-ink-3">No balance history for this period.</p>} skeleton={<Skeleton tall lines={1} />} compact>
              {(line) => (
                <div className="h-28" aria-label="Balance over time">
                  <LineArt values={line.values} tips={line.tips} width={1000} height={140} tone="ink" className="h-full w-full" />
                </div>
              )}
            </StateView>
          ) : null}
          {view.chart === 'flows' ? <FlowChartPanel view={view.flows} label="Money in and out" empty="No money in or out in this period." /> : null}
        </div>
      </div>

      <div className="mt-10">
        <StateView view={view.months} empty="No transactions on this account yet." skeleton={<Skeleton lines={6} />}>
          {({ months }) => (
            <div className="space-y-14">
              <LedgerMonths months={months} onOpen={view.openTransaction} />
              <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel="That is everything on this account." />
            </div>
          )}
        </StateView>
      </div>
    </Sheet>
  )
}

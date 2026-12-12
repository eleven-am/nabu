import { MerchantMark } from '@/ui/MerchantMark'
import type { ReactNode } from 'react'
import { Sheet } from '@/ui/Sheet'
import { StillWorking } from '@/ui/StillWorking'
import { Button } from '@/ui/Button'
import { DownloadLink } from '@/ui/DownloadLink'
import { Segmented } from '@/ui/Segmented'
import { Section } from '@/ui/PageHeader'
import { FormError, Select, TextInput } from '@/ui/Field'
import { Skeleton, StateView } from '@/ui/StateView'
import { LoadMore } from '@/ui/LoadMore'
import type { Uuid } from '@/lib/contract/types'
import { CategoryPicker } from '@/features/categories/CategoryPicker'
import { CategoryTag } from '@/features/categories/CategoryTag'
import { EntityHeader } from '@/features/payees/components/EntityHeader'
import { TabMembership } from '@/features/tabs/components/TabMembership'
import { useTransactionSheetViewModel } from '../hooks/useTransactionSheetViewModel'
import { LedgerRow } from './LedgerRow'

const cadence = { monthly: 'Monthly', quarterly: 'Every quarter', yearly: 'Yearly' } as const

function Detail({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[110px_1fr] gap-4 py-2.5">
      <dt className="text-[13px] text-ink-3">{label}</dt>
      <dd className="min-w-0 break-words text-[13.5px] text-ink">{children}</dd>
    </div>
  )
}

export function TransactionSheet() {
  const view = useTransactionSheetViewModel()
  if (!view.row || !view.current) return null
  const row = view.row
  const movedTo = view.accounts.find((account) => account.id === view.move?.accountId)
  return (
    <Sheet title={row.name} open={view.open} onClose={view.close}>
      <EntityHeader
        name={row.name}
        mark={<MerchantMark logoUrl={row.logoUrl} color={view.current.color} size="large" />}
        payeeKey={row.kind !== 'move' ? row.payeeKey : null}
        amount={{ amount: row.amount, currency: row.currency, direction: row.shownDirection ?? undefined }}
      />

      <StillWorking stalled={view.stalled} />

      {row.doubtNote ? <p className="mt-6 rounded-xl border border-line-strong px-4 py-3 text-[13px] text-ink">{row.doubtNote}</p> : null}

      <dl className="mt-8 divide-y divide-line border-y border-line">
        <Detail label="Date">
          {row.when}
          {row.pending ? <span className="text-ink-3"> · pending</span> : null}
        </Detail>
        <Detail label="Account">{row.account}</Detail>
        {view.categorised ? (
          <Detail label="Category">
            <CategoryTag label={view.current} />
            <span className="block text-[12px] text-ink-3">{view.current.source}</span>
            {view.current.hint ? <span className="block text-[12px] text-ink-3">{view.current.hint}</span> : null}
          </Detail>
        ) : null}
        {row.payeeMerge ? (
          <Detail label="Payee">
            {row.payeeMerge.name} is the same payee as {row.name}
            {row.payeeMerge.source === 'website' ? ' (same website)' : ''}
            <Button tone="text" className="flex" disabled={view.busy} onClick={view.notSamePayee}>
              Not the same payee
            </Button>
          </Detail>
        ) : null}
      </dl>

      {view.receiptUrl ? (
        <div className="mt-4">
          <DownloadLink href={view.receiptUrl}>Download receipt</DownloadLink>
        </div>
      ) : null}

      <Section title="Bank lines" className="mt-10">
        {row.why ? <p className="mb-3 text-[13px] text-ink-2">{row.why}</p> : null}
        <StateView view={view.lines} empty="The bank lines of this payment could not be found." compact skeleton={<Skeleton lines={2} />}>
          {(ready) => (
            <ul>
              {ready.lines.map((line) => (
                <LedgerRow
                  key={line.id}
                  name={line.account}
                  detail={line.when}
                  amount={line.amount}
                  currency={line.currency}
                  direction={line.direction}
                  note={<span className="block break-words font-mono text-[12px] text-ink-2">{line.text}</span>}
                  aside={
                    row.lineCount > 1 ? (
                      <Button tone="text" disabled={view.busy} onClick={() => void view.split(line.id as Uuid)}>
                        Split
                      </Button>
                    ) : null
                  }
                />
              ))}
            </ul>
          )}
        </StateView>
        <LoadMore hasMore={view.hasMoreLines} loading={view.loadingMoreLines} onLoad={view.loadMoreLines} endLabel="" />
        <div className="mt-4 flex flex-wrap gap-x-5 gap-y-2">
          <Button tone="text" disabled={view.busy} onClick={view.mergeWith}>
            Merge with…
          </Button>
          {row.kind !== 'move' ? (
            <Button tone="text" disabled={view.busy} onClick={() => view.chooseMove({ accountId: '', alwaysForPayee: false })}>
              This is a move between my accounts
            </Button>
          ) : null}
          {row.kind === 'move' || row.doubt === 'possibleMove' ? (
            <Button tone="text" disabled={view.busy} onClick={view.notAMove}>
              Not a move
            </Button>
          ) : null}
          {row.doubt === 'possibleDuplicate' ? (
            <Button tone="text" disabled={view.busy} onClick={view.keepSeparate}>
              Keep separate
            </Button>
          ) : null}
          {row.kind === 'move' && row.counterAccountID === null ? (
            <Button tone="text" disabled={view.busy} onClick={() => view.chooseMove({ accountId: '', alwaysForPayee: false })}>
              Pick the other account
            </Button>
          ) : null}
          {view.moneyIn && (row.kind !== 'refund' || row.doubt !== 'none') ? (
            <Button tone="text" disabled={view.busy} onClick={view.isRefund}>
              This is a refund
            </Button>
          ) : null}
          {view.moneyIn && (row.kind !== 'income' || row.doubt !== 'none') ? (
            <Button tone="text" disabled={view.busy} onClick={view.isIncome}>
              This is income
            </Button>
          ) : null}
          {row.payeeKey ? (
            <Button tone="text" disabled={view.busy} onClick={view.samePayeeAs}>
              Same payee as…
            </Button>
          ) : null}
        </div>
        {view.move ? (
          <form
            aria-label="Move between my accounts"
            className="mt-4 space-y-3"
            onSubmit={(event) => {
              event.preventDefault()
              void view.confirmMove()
            }}
          >
            <Select aria-label="Other account" value={view.move.accountId} onChange={(event) => view.refineMove({ accountId: event.target.value })} className="w-full text-[13px]">
              <option value="">I don't know which account</option>
              {view.accounts.map((account) => (
                <option key={account.id} value={account.id}>
                  {account.label}
                </option>
              ))}
            </Select>
            {row.payeeKey ? (
              <label className="flex items-center gap-2 text-[13px] text-ink-2">
                <input type="checkbox" checked={view.move.alwaysForPayee} onChange={(event) => view.refineMove({ alwaysForPayee: event.target.checked })} />
                {movedTo ? `Every line from ${row.name} is a move to ${movedTo.label}` : `Every line from ${row.name} is a move between my accounts`}
              </label>
            ) : null}
            <FormError message={view.failure} />
            <div className="flex gap-3">
              <Button tone="line" type="submit" busy={view.busy}>
                Save move
              </Button>
              <Button tone="text" disabled={view.busy} onClick={() => view.chooseMove(null)}>
                Cancel
              </Button>
            </div>
          </form>
        ) : null}
      </Section>

      {row.payeeKey ? (
        <div className="mt-6">
          {view.website === null ? (
            <Button tone="text" onClick={() => view.editWebsite('')}>
              Logo wrong or missing? Set {row.name}'s website
            </Button>
          ) : (
            <form
              aria-label={`${row.name} website`}
              onSubmit={(event) => {
                event.preventDefault()
                void view.saveWebsite()
              }}
            >
              <div className="flex items-center gap-3">
                <TextInput value={view.website} onChange={(event) => view.editWebsite(event.target.value)} placeholder="example.com" aria-label={`${row.name} website`} spellCheck={false} autoFocus className="flex-1 text-[13px]" />
                <Button tone="line" type="submit" busy={view.busy}>
                  Save
                </Button>
              </div>
              <FormError message={view.failure} className="mt-2" />
            </form>
          )}
        </div>
      ) : null}

      {row.kind === 'purchase' && (view.recurring.state === 'ready' || view.recurring.state === 'error') ? (
        <Section title="Recurring" className="mt-10">
          <StateView view={view.recurring} empty={null} compact>
            {({ series }) =>
              series.hidden ? (
                <div className="flex items-center justify-between gap-4">
                  <p className="text-[14px] text-ink-3">Hidden from recurring</p>
                  <Button tone="text" disabled={view.busy} onClick={view.restoreRecurring}>
                    Restore
                  </Button>
                </div>
              ) : (
                <div className="flex items-center justify-between gap-4">
                  <p className="text-[14px] text-ink">{series.line}</p>
                  <Button tone="text" disabled={view.busy} onClick={view.dismissRecurring}>
                    Not recurring
                  </Button>
                </div>
              )
            }
          </StateView>
        </Section>
      ) : null}

      {view.canMarkRecurring ? (
        <Section title="Mark as recurring" className="mt-10">
          <div className="flex flex-wrap gap-2">
            {(Object.keys(cadence) as (keyof typeof cadence)[]).map((frequency) => (
              <Button key={frequency} tone="line" disabled={view.busy} onClick={() => view.markRecurring(frequency)}>
                {cadence[frequency]}
              </Button>
            ))}
          </div>
          {view.trackablePrice ? (
            <Button tone="text" className="mt-3" disabled={view.busy} onClick={view.trackAtThisPrice}>
              Track this price separately
            </Button>
          ) : null}
        </Section>
      ) : null}

      <TabMembership eventId={row.id} />

      {view.categorised ? (
        <Section title="Change category" className="mt-10">
          {view.canUsePayee ? (
            <div className="mb-4">
              <Segmented
                label="Apply to"
                options={[
                  { value: 'payee', label: `Every ${row.name}` },
                  { value: 'event', label: 'Just this one' },
                ]}
                value={view.scope}
                onChange={view.setScope}
              />
            </div>
          ) : null}
          <CategoryPicker label="Category" options={view.options} disabled={view.busy} onPick={(option) => void view.assign(option.id)} />
          <div className="mt-4 flex gap-5 px-3">
            {view.canUncategorise ? (
              <Button tone="text" disabled={view.busy} onClick={view.uncategorise}>
                Uncategorise
              </Button>
            ) : null}
            <Button tone="text" disabled={view.busy} onClick={view.resetToAutomatic}>
              Reset to automatic
            </Button>
          </div>
        </Section>
      ) : null}
    </Sheet>
  )
}

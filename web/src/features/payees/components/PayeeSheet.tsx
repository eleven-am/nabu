import { MerchantMark } from '@/ui/MerchantMark'
import type { ReactNode } from 'react'
import { Sheet } from '@/ui/Sheet'
import { StillWorking } from '@/ui/StillWorking'
import { Money } from '@/ui/Money'
import { FlowBars } from '@/ui/FlowBars'
import { Button } from '@/ui/Button'
import { ConfirmAction } from '@/ui/ConfirmAction'
import { LoadMore } from '@/ui/LoadMore'
import { FormError, TextInput } from '@/ui/Field'
import { Section } from '@/ui/PageHeader'
import { Skeleton, StateView } from '@/ui/StateView'
import { cx } from '@/ui/cx'
import { CategoryPicker } from '@/features/categories/CategoryPicker'
import { CategoryTag } from '@/features/categories/CategoryTag'
import { LedgerRow } from '@/features/transactions/components/LedgerRow'
import { LedgerMonths } from '@/features/transactions/components/LedgerMonths'
import type { PayeeStanding, PayeeStats } from '../data/payee'
import { usePayeeSheetTarget } from '../hooks/usePayeeSheetTarget'
import { usePayeeViewModel } from '../hooks/usePayeeViewModel'
import { EntityHeader } from './EntityHeader'

const standingTone: Record<PayeeStanding, string> = {
  Due: 'text-ink-2',
  Maybe: 'text-cat-amber',
  Ended: 'text-ink-3',
  Hidden: 'text-ink-3',
}

export function PayeeSheet() {
  const { payeeKey, close } = usePayeeSheetTarget()
  if (payeeKey === null) return null
  return <PayeeDetail key={payeeKey} payeeKey={payeeKey} onClose={close} />
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-[12px] text-ink-3">{label}</dt>
      <dd className="mt-1 text-[14px] text-ink">{children}</dd>
    </div>
  )
}

function PayeeDetail({ payeeKey, onClose }: { payeeKey: string; onClose: () => void }) {
  const view = usePayeeViewModel(payeeKey)
  const title = view.view.state === 'ready' ? view.view.name : 'Payee'
  return (
    <Sheet title={title} open onClose={onClose}>
      <StateView view={view.view} empty="No transactions with this payee were found." skeleton={<Skeleton lines={6} />} compact>
        {(payee) => (
          <>
            <EntityHeader
              name={payee.name}
              mark={<MerchantMark logoUrl={payee.logoUrl} color={payee.category.color} size="large" />}
              detail={
                <>
                  <span className="truncate">{payee.website ?? 'No website'}</span>
                  <span aria-hidden>·</span>
                  <CategoryTag label={payee.category} className="shrink-0 text-ink-2" />
                </>
              }
            />
            {payee.stats ? <PayeeTotals stats={payee.stats} /> : null}

            <section aria-label="Payee actions" className="mt-5">
              <div className="flex flex-wrap items-baseline gap-x-5 gap-y-2">
                <Button tone="text" disabled title="Renaming is not available yet">
                  Rename
                </Button>
                <Button tone="text" disabled={view.busy} aria-expanded={view.panel === 'website'} onClick={() => view.togglePanel('website')}>
                  {payee.website ? 'Change website' : 'Set website'}
                </Button>
                <Button tone="text" disabled={view.busy} aria-expanded={view.panel === 'category'} onClick={() => view.togglePanel('category')}>
                  Change category for all
                </Button>
                <Button tone="text" disabled={view.busy} onClick={view.samePayeeAs}>
                  Same payee as…
                </Button>
                {payee.ownAccount ? null : <ConfirmAction action="This is my own account" subject={payee.name} question={`Every ${payee.name} line becomes a move between your accounts?`} onConfirm={() => void view.markOwnAccount()} />}
              </div>
              <StillWorking stalled={view.stalled} />

              {view.panel === 'website' ? (
                <form
                  aria-label={`${payee.name} website`}
                  className="mt-4"
                  onSubmit={(event) => {
                    event.preventDefault()
                    void view.saveWebsite()
                  }}
                >
                  <div className="flex items-center gap-3">
                    <TextInput value={view.website} onChange={(event) => view.editWebsite(event.target.value)} placeholder="example.com" aria-label={`${payee.name} website`} spellCheck={false} autoFocus className="flex-1 text-[13px]" />
                    <Button tone="line" type="submit" busy={view.busy}>
                      Save
                    </Button>
                  </div>
                  <FormError message={view.failure} className="mt-2" />
                </form>
              ) : null}

              {view.panel === 'category' ? (
                <div className="mt-4">
                  <CategoryPicker label={`Category for every ${payee.name} payment`} options={view.categoryOptions} disabled={view.busy} onPick={(option) => void view.assignCategory(option)} />
                </div>
              ) : null}
            </section>

            {payee.stats ? (
              <Section title={`${payee.stats.leading === 'received' ? 'Received' : 'Paid'} over the last 12 months`} className="mt-10">
                <div className="-mt-12 pt-16">
                  <FlowBars columns={payee.stats.chart.columns} height={64} />
                </div>
              </Section>
            ) : null}

            {payee.series.length > 0 ? (
              <Section title="Recurring" className="mt-10">
                <ul>
                  {payee.series.map(({ series, standing }) => (
                    <LedgerRow
                      key={series.id}
                      name={series.terms}
                      detail={series.timing}
                      amount={series.amount}
                      currency={series.currency}
                      muted={standing !== 'Due'}
                      aside={<span className={cx('text-[12px]', standingTone[standing])}>{standing}</span>}
                      onOpen={() => view.openSeries(series.id)}
                      openLabel={`${series.terms}, payment history`}
                    />
                  ))}
                </ul>
              </Section>
            ) : null}

            {payee.aliases.length > 0 ? (
              <Section title="Also known as" className="mt-10">
                <ul className="divide-y divide-line border-y border-line">
                  {payee.aliases.map((alias) => (
                    <li key={alias.payeeKey} className="flex items-center justify-between gap-4 py-2.5">
                      <span className="min-w-0 truncate text-[13px] text-ink">{alias.name}</span>
                      <Button tone="text" disabled={view.busy} onClick={() => void view.keepApart(alias)}>
                        Keep apart
                      </Button>
                    </li>
                  ))}
                </ul>
              </Section>
            ) : null}

            <Section title="Transactions" className="mt-10">
              <LedgerMonths months={payee.months} onOpen={view.openTransaction} />
              <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel="That is everything." />
            </Section>
          </>
        )}
      </StateView>
    </Sheet>
  )
}

function PayeeTotals({ stats }: { stats: PayeeStats }) {
  const [main, ...others] = stats.totals
  if (!main) return null
  const received = stats.leading === 'received'
  const headline = received ? main.received : main.paid
  const thisYear = received ? main.receivedThisYear : main.paidThisYear
  const direction = received ? 'credit' : undefined
  return (
    <section aria-label="Totals" className="mt-8">
      <p className="text-[13px] text-ink-3">{received ? 'Received all time' : 'Paid all time'}</p>
      <div className="mt-3">
        <Money amount={headline} currency={main.currency} direction={direction} size="large" />
      </div>
      {others.length > 0 ? (
        <p className="mt-3 flex flex-wrap gap-x-4">
          {others.map((total) => (
            <Money key={total.currency} amount={received ? total.received : total.paid} currency={total.currency} direction={direction} muted />
          ))}
        </p>
      ) : null}
      <dl className="mt-6 grid grid-cols-2 gap-x-6 gap-y-4 border-y border-line py-4">
        <Stat label="This year">
          <Money amount={thisYear} currency={main.currency} direction={direction} />
        </Stat>
        {received && stats.paidAny ? (
          <Stat label="Paid to them">
            <Money amount={main.paid} currency={main.currency} />
          </Stat>
        ) : null}
        {!received && stats.receivedAny ? (
          <Stat label="Received from them">
            <Money amount={main.received} currency={main.currency} direction="credit" />
          </Stat>
        ) : null}
        <Stat label="Transactions">
          <span className="figures">{stats.count}</span>
        </Stat>
        <Stat label="First and last">
          {stats.span}
        </Stat>
      </dl>
    </section>
  )
}

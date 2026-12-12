import { MerchantMark } from '@/ui/MerchantMark'
import { Sheet } from '@/ui/Sheet'
import { StillWorking } from '@/ui/StillWorking'
import { Section } from '@/ui/PageHeader'
import { TextLink } from '@/ui/TextLink'
import { Skeleton, StateView } from '@/ui/StateView'
import { LoadMore } from '@/ui/LoadMore'
import { Switch } from '@/ui/Switch'
import { EntityHeader } from '@/features/payees/components/EntityHeader'
import { LedgerRow } from '@/features/transactions/components/LedgerRow'
import { useRecurringHistoryViewModel } from '../hooks/useRecurringHistoryViewModel'
import { PriceChange } from './PriceChange'

export function RecurringHistorySheet() {
  const { open, summary, history, hasMorePayments, loadingMorePayments, loadMorePayments, amountVaries, canChangePricing, stalled, setAmountVaries, close } = useRecurringHistoryViewModel()
  return (
    <Sheet title={summary.state === 'ready' ? summary.series.name : 'Recurring payment'} open={open} onClose={close}>
      <StateView view={summary} empty="This recurring payment no longer exists." skeleton={<Skeleton lines={3} />} compact>
        {({ series, transactions }) => (
          <>
            <EntityHeader
              name={series.name}
              mark={<MerchantMark logoUrl={series.logoUrl} color={series.category.color} size="large" />}
              payeeKey={series.payeeKey}
              amount={{ amount: series.amount, currency: series.currency }}
            >
              <p className="mt-3 text-[13px] text-ink-2">{series.line}</p>
              <PriceChange change={series.priceChange} />
            </EntityHeader>

            <div className="mt-6 border-y border-line">
              <Switch label="Amount varies" checked={amountVaries} disabled={!canChangePricing} onChange={setAmountVaries} />
              <StillWorking stalled={stalled} />
            </div>

            <Section title="Payments" className="mt-10">
              <StateView view={history} empty="No payments of this series are left in your accounts." skeleton={<Skeleton lines={4} />} compact>
                {({ payments }) => (
                  <ul>
                    {payments.map((payment) => (
                      <LedgerRow key={payment.id} name={payment.when} detail={payment.account} amount={payment.amount} currency={payment.currency} />
                    ))}
                  </ul>
                )}
              </StateView>
              <LoadMore hasMore={hasMorePayments} loading={loadingMorePayments} onLoad={loadMorePayments} endLabel="" />
              <TextLink to="/transactions" search={transactions} className="mt-4 inline-block">
                Search transactions for {series.name}
              </TextLink>
            </Section>
          </>
        )}
      </StateView>
    </Sheet>
  )
}

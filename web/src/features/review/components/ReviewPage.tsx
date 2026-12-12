import { PageHeader, Section } from '@/ui/PageHeader'
import { Money } from '@/ui/Money'
import { MerchantMark } from '@/ui/MerchantMark'
import { Button } from '@/ui/Button'
import { TextLink } from '@/ui/TextLink'
import { Skeleton, StateView } from '@/ui/StateView'
import { LoadMore } from '@/ui/LoadMore'
import { uncategorized } from '@/features/categories/catalogue'
import { CategoryPicker } from '@/features/categories/CategoryPicker'
import { useReviewViewModel } from '../hooks/useReviewViewModel'
import { SimilarPayeesOffer } from '@/features/categories/SimilarPayeesOffer'
import { NeedsALook } from './NeedsALook'
import { PickPrompt } from '@/features/transactions/components/PickPrompt'

export function ReviewPage() {
  const { view, hasMorePayees, loadingMorePayees, loadMorePayees, toLook, hasMoreToLook, loadingMoreToLook, loadMoreToLook, look, prompt, picking, options, pickerFor, openPicker, file, busy } = useReviewViewModel()
  return (
    <div>
      <PageHeader title="Review" />
      <PickPrompt prompt={prompt} busy={picking} />
      <NeedsALook rows={toLook} onOpen={look} hasMore={hasMoreToLook} loadingMore={loadingMoreToLook} onLoadMore={loadMoreToLook} />
      <SimilarPayeesOffer />
      <Section title="Needs a category">
        <StateView view={view} empty="Everything is categorised." skeleton={<Skeleton lines={8} />}>
          {(ready) => (
            <ul className="rise">
              {ready.rows.map((row) => (
                <li key={row.payeeKey ?? 'other-payments'} className="py-3.5">
                  <div className="flex items-center gap-3.5">
                    <MerchantMark logoUrl={row.logoUrl} color={uncategorized.color} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[15px] text-ink">{row.name}</span>
                      <span className="block text-[12px] text-ink-3">{row.activity}</span>
                    </span>
                    <span className="flex flex-col items-end text-[15px]">
                      {row.totals.map((total) => (
                        <Money key={total.currency} amount={total.amount} currency={total.currency} />
                      ))}
                    </span>
                    {row.payeeKey === null ? (
                      <TextLink to="/transactions" search={{ category: 'none', direction: 'debit' }} className="w-40 shrink-0">
                        File them one by one
                      </TextLink>
                    ) : (
                      <Button tone="text" aria-expanded={pickerFor === row.payeeKey} aria-label={`Choose a category for ${row.name}`} onClick={() => openPicker(row)} className="w-40 shrink-0">
                        Choose a category
                      </Button>
                    )}
                  </div>
                  {row.payeeKey !== null && pickerFor === row.payeeKey ? (
                    <div className="mt-3">
                      <CategoryPicker label={`Category for ${row.name}`} options={options} disabled={busy} onPick={(option) => void file(row, option)} />
                    </div>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </StateView>
        <LoadMore hasMore={hasMorePayees} loading={loadingMorePayees} onLoad={loadMorePayees} endLabel="" />
      </Section>
    </div>
  )
}

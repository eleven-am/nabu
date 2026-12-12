import { Button } from '@/ui/Button'
import { LoadMore } from '@/ui/LoadMore'
import { useSimilarPayeesOfferViewModel } from './hooks/useSimilarPayeesOfferViewModel'

export function SimilarPayeesOffer() {
  const { offer, categoryName, busy, confirm, dismiss, hasMore, loadingMore, loadMore } = useSimilarPayeesOfferViewModel()
  if (!offer) return null
  return (
    <section aria-label="Similar payees" className="rise mb-10 rounded-2xl border border-line-strong px-5 py-4">
      <p className="text-[14px] text-ink">{offer.headline}</p>
      <ul className="mt-2 max-h-64 space-y-0.5 overflow-y-auto text-[13px] text-ink-2">
        {offer.payees.map((payee) => (
          <li key={payee.payeeKey}>
            {payee.name}
            {payee.category ? <span className="text-ink-3"> · now {payee.category}</span> : null}
          </li>
        ))}
        <li>
          <LoadMore hasMore={hasMore} loading={loadingMore} onLoad={loadMore} endLabel="" />
        </li>
      </ul>
      <div className="mt-4 flex items-center gap-3">
        <Button tone="primary" busy={busy} onClick={() => void confirm()}>
          File under {categoryName}
        </Button>
        <Button tone="text" disabled={busy} onClick={dismiss}>
          Dismiss
        </Button>
      </div>
    </section>
  )
}

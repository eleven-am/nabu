import { Section } from '@/ui/PageHeader'
import type { TransactionRowView } from '@/features/transactions/data/mappers'
import { LedgerRow } from '@/features/transactions/components/LedgerRow'
import { LoadMore } from '@/ui/LoadMore'

interface NeedsALookProps {
  rows: TransactionRowView[]
  onOpen: (row: TransactionRowView) => void
  hasMore: boolean
  loadingMore: boolean
  onLoadMore: () => void
}

export function NeedsALook({ rows, onOpen, hasMore, loadingMore, onLoadMore }: NeedsALookProps) {
  if (rows.length === 0) return null
  return (
    <Section title="Needs a look" className="rise mb-12">
      <ul>
        {rows.map((row) => (
          <LedgerRow
            key={row.id}
            name={row.name}
            detail={row.doubtNote ? `${row.when} · ${row.doubtNote}` : row.when}
            amount={row.amount}
            currency={row.currency}
            direction={row.shownDirection ?? undefined}
            mark={{ logoUrl: row.logoUrl, color: row.categoryLabel.color }}
            onOpen={() => onOpen(row)}
            openLabel={row.openLabel}
          />
        ))}
      </ul>
      <LoadMore hasMore={hasMore} loading={loadingMore} onLoad={onLoadMore} endLabel="" />
    </Section>
  )
}

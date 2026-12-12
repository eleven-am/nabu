import { Section } from '@/ui/PageHeader'
import { CategoryTag } from '@/features/categories/CategoryTag'
import type { DayGroupView, TransactionRowView } from '../data/mappers'
import { LedgerRow } from './LedgerRow'

export function DayGroup({ day, onOpen }: { day: DayGroupView; onOpen: (row: TransactionRowView) => void }) {
  return (
    <Section title={day.heading} className="rise">
      <ul>
        {day.rows.map((row) => (
          <LedgerRow
            key={row.id}
            name={row.name}
            detail={
              <>
                <CategoryTag label={row.categoryLabel} />
                {row.detail ? ` · ${row.detail}` : ''}
              </>
            }
            amount={row.amount}
            currency={row.currency}
            direction={row.shownDirection ?? undefined}
            mark={{ logoUrl: row.logoUrl, color: row.categoryLabel.color }}
            payeeKey={row.kind === 'move' ? null : row.payeeKey}
            onOpen={() => onOpen(row)}
            openLabel={row.openLabel}
          />
        ))}
      </ul>
    </Section>
  )
}

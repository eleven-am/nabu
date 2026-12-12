import { useId } from 'react'
import type { MonthGroupView, MonthTotalLine, TransactionRowView } from '../data/mappers'
import { DayGroup } from './DayGroup'

function MonthDivider({ id, heading, totals }: { id: string; heading: string; totals: MonthTotalLine[] | null }) {
  return (
    <div className="mb-6 grid grid-cols-[minmax(1.5rem,1fr)_auto_minmax(1.5rem,1fr)] items-center gap-x-1 py-3 text-[12px] text-ink-3 @lg:flex">
      <span aria-hidden="true" className="col-start-1 row-span-2 row-start-1 mx-2 h-px bg-line-strong @lg:min-w-6 @lg:flex-1" />
      <h2 id={id} className="col-start-2 row-start-1 justify-self-center whitespace-nowrap font-normal @lg:shrink-0">
        {heading}
      </h2>
      {totals && totals.length > 0 ? (
        <div className="col-start-2 row-start-2 mt-0.5 flex flex-col items-center @lg:mt-0 @lg:shrink-0 @lg:flex-row @lg:gap-1">
          {totals.map((line) => (
            <p key={line.currency} className="figures flex gap-1 whitespace-nowrap">
              <span aria-hidden="true" className="hidden @lg:inline">
                ·
              </span>
              <span>{line.text}</span>
            </p>
          ))}
        </div>
      ) : null}
      <span aria-hidden="true" className="col-start-3 row-span-2 row-start-1 mx-2 h-px bg-line-strong @lg:min-w-6 @lg:flex-1" />
    </div>
  )
}

function MonthGroup({ month, onOpen }: { month: MonthGroupView; onOpen: (row: TransactionRowView) => void }) {
  const headingId = useId()
  return (
    <section aria-labelledby={headingId} className="@container">
      <MonthDivider id={headingId} heading={month.heading} totals={month.totals} />
      <div className="space-y-10">
        {month.days.map((day) => (
          <DayGroup key={day.date} day={day} onOpen={onOpen} />
        ))}
      </div>
    </section>
  )
}

export function LedgerMonths({ months, onOpen }: { months: MonthGroupView[]; onOpen: (row: TransactionRowView) => void }) {
  return (
    <div className="space-y-14">
      {months.map((month) => (
        <MonthGroup key={month.month} month={month} onOpen={onOpen} />
      ))}
    </div>
  )
}

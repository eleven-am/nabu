import { Link } from '@tanstack/react-router'
import type { IsoDate } from '@/lib/contract/types'
import { Money } from '@/ui/Money'
import { TextLink } from '@/ui/TextLink'
import { CategoryTag } from '@/features/categories/CategoryTag'
import type { CategoryLine } from '../data/history'

export function CategoryBreakdown({ lines, coverage, currency, span }: { lines: CategoryLine[]; coverage: number | null; currency: string; span: { from: IsoDate; to: IsoDate } }) {
  if (lines.length === 0) return null
  return (
    <div className="mt-14">
      {coverage === null ? null : coverage < 100 ? (
        <TextLink to="/review" className="mb-3 inline-block">
          {coverage}% categorised · review the rest
        </TextLink>
      ) : (
        <p className="mb-3 text-[12px] text-ink-3">{coverage}% categorised</p>
      )}
      <ul className="space-y-1" aria-label="Spending by category">
        {lines.map((line) => (
          <li key={line.key}>
            <Link
              to="/transactions"
              search={{ from: span.from, to: span.to, category: line.key }}
              className="-mx-3 grid grid-cols-[1fr_auto] items-center gap-x-6 gap-y-2 rounded-xl px-3 py-2.5 transition-colors hover:bg-ink/[0.03] md:grid-cols-[180px_1fr_auto]"
            >
              <CategoryTag label={line} className="text-[13.5px] text-ink-2" />
              <span className="order-3 col-span-2 h-px md:order-none md:col-span-1" aria-hidden>
                <span className="block h-px origin-left" style={{ width: `${Math.max(line.weight * 100, 1)}%`, background: line.color }} />
              </span>
              <Money amount={line.total} currency={currency} />
            </Link>
          </li>
        ))}
      </ul>
    </div>
  )
}

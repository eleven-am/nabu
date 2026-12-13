import { Link } from '@tanstack/react-router'
import { LineArt } from '@/ui/LineArt'
import { openedSearch } from '@/ui/sheetRoute'
import { useCurrentPage } from '@/features/payees/hooks/useCurrentPage'
import type { AccountView } from '../data/mappers'
import { AccountBalance } from './AccountBalance'

export function AccountRow({ account }: { account: AccountView }) {
  const page = useCurrentPage()
  return (
    <li className="relative -mx-3 grid grid-cols-[minmax(0,1fr)_7.5rem] items-center gap-x-6 gap-y-1 rounded-xl px-3 py-4 transition-colors hover:bg-ink/[0.03] md:grid-cols-[minmax(0,1fr)_200px_7.5rem]">
      <div className="min-w-0">
        <Link
          from={page}
          to="."
          search={(previous) => openedSearch(previous, 'account', account.id)}
          resetScroll={false}
          className="block truncate text-[15px] text-ink outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-2 focus-visible:after:ring-ink/20"
        >
          {account.name}
        </Link>
        <p className="mt-0.5 text-[12px] text-ink-3">{account.ibanTail}</p>
        {account.gapNotice ? <p className="mt-0.5 text-[12px] text-accent">{account.gapNotice}</p> : null}
      </div>
      <div className="hidden h-8 opacity-40 md:block">
        {account.balanceReported ? <LineArt values={account.trace} width={200} height={32} fill={false} /> : <FlatLine width={200} height={32} />}
      </div>
      <div className="text-right">
        <AccountBalance account={account} />
      </div>
    </li>
  )
}

function FlatLine({ width, height }: { width: number; height: number }) {
  return (
    <svg width="100%" viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" aria-hidden>
      <path d={`M3,${height / 2} L${width - 3},${height / 2}`} fill="none" stroke="var(--ink)" strokeWidth="1.1" strokeLinecap="round" />
    </svg>
  )
}

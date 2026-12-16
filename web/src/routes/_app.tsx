import { createFileRoute, redirect } from '@tanstack/react-router'
import { AppShell } from '@/features/shell/components/AppShell'
import { payeeSearch } from '@/features/payees/data/search'
import { transactionSheetSearch } from '@/features/transactions/data/search'
import { recurringSheetSearch } from '@/features/recurring/data/search'
import { connectSheetSearch } from '@/features/banks/data/search'
import { settingsSheetSearch } from '@/features/settings/data/search'
import { accountSheetSearch } from '@/features/accounts/data/search'
import { tabSheetSearch } from '@/features/tabs/data/search'
import { syncsSheetSearch } from '@/features/sync/data/search'
import { payeeSheet } from '@/features/payees/state/sheet'
import { transactionSheet } from '@/features/transactions/state/sheet'
import { recurringHistorySheet } from '@/features/recurring/state/historySheet'
import { connectDraft } from '@/features/banks/state/connect'
import { settingsSheet } from '@/features/settings/state/sheet'
import { accountSheet } from '@/features/accounts/state/sheet'
import { addToTabSheet } from '@/features/tabs/state/addSheet'
import { syncHistorySheet } from '@/features/sync/state/historySheet'
import type { Uuid } from '@/lib/contract/types'
import '@/features/settings/sheetRegistration'
import '@/features/banks/sheetRegistration'
import '@/features/accounts/sheetRegistration'
import '@/features/sync/sheetRegistration'
import '@/features/payees/sheetRegistration'
import '@/features/recurring/sheetRegistration'
import '@/features/tabs/sheetRegistration'
import '@/features/transactions/sheetRegistration'

const sheetSearch = payeeSearch.extend(transactionSheetSearch.shape).extend(recurringSheetSearch.shape).extend(connectSheetSearch.shape).extend(settingsSheetSearch.shape).extend(accountSheetSearch.shape).extend(tabSheetSearch.shape).extend(syncsSheetSearch.shape)

type SheetSearch = typeof sheetSearch._output

function followSheets({ search }: { search: SheetSearch }) {
  payeeSheet.follow(search.payeeSheet ?? null)
  transactionSheet.follow((search.transactionSheet as Uuid | undefined) ?? null)
  recurringHistorySheet.follow((search.recurringSheet as Uuid | undefined) ?? null)
  connectDraft.follow(search.connectSheet ?? false)
  syncHistorySheet.follow(search.syncsSheet ?? false)
  settingsSheet.follow(search.settingsSheet ?? null)
  accountSheet.follow((search.accountSheet as Uuid | undefined) ?? null)
  addToTabSheet.follow((search.tabSheet as Uuid | undefined) ?? null)
}

export const Route = createFileRoute('/_app')({
  validateSearch: sheetSearch,
  beforeLoad: async ({ context, location }) => {
    const { session, setup } = await context.arrival()
    const needsAdmin = setup?.needsAdmin ?? null
    if (needsAdmin) throw redirect({ to: '/setup' })
    if (session.status !== 'signedIn') throw redirect({ to: '/login', search: { redirect: location.href } })
  },
  onEnter: followSheets,
  onStay: followSheets,
  component: AppShell,
})

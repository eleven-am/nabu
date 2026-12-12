import { createFileRoute } from '@tanstack/react-router'
import { FEED_PAGE_SIZE } from '@/lib/data/limits'
import { filterOf, transactionSearch } from '@/features/transactions/data/search'
import { TransactionsPage } from '@/features/transactions/components/TransactionsPage'

export const Route = createFileRoute('/_app/transactions')({
  validateSearch: transactionSearch,
  loader: ({ context, location }) => {
    void context.prefetch.pages('transactions', { filter: filterOf(transactionSearch.parse(location.search)), take: FEED_PAGE_SIZE })
  },
  component: TransactionsPage,
})

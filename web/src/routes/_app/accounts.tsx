import { createFileRoute } from '@tanstack/react-router'
import { AccountsPage } from '@/features/accounts/components/AccountsPage'

export const Route = createFileRoute('/_app/accounts')({
  loader: ({ context }) => context.prefetch.pages('bankAccounts', undefined),
  component: AccountsPage,
})

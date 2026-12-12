import { createFileRoute } from '@tanstack/react-router'
import { bankCallbackSearch } from '@/features/banks/data/callback'
import { BankCallbackPage } from '@/features/banks/components/BankCallbackPage'

export const Route = createFileRoute('/bank-callback')({
  validateSearch: bankCallbackSearch,
  beforeLoad: async ({ context }) => {
    await context.session.resolve()
  },
  component: BankCallbackPage,
})

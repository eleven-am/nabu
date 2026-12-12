import { createFileRoute } from '@tanstack/react-router'
import { PrivacyPage } from '@/features/legal/components/PrivacyPage'

export const Route = createFileRoute('/privacy')({
  beforeLoad: async ({ context }) => {
    await context.session.resolve()
  },
  component: PrivacyPage,
})

import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'
import { ConsentPage } from '@/features/consent/components/ConsentPage'

export const Route = createFileRoute('/consent')({
  validateSearch: z.object({ request: z.string().min(1).max(128) }),
  beforeLoad: async ({ context }) => {
    await context.session.resolve()
  },
  component: ConsentPage,
})

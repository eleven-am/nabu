import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'
import { OverviewPage } from '@/features/overview/components/OverviewPage'
import { HISTORY_MONTHS } from '@/features/overview/data/history'

export const Route = createFileRoute('/_app/')({
  validateSearch: linkSearch({
    frame: z.enum(['month', 'year', 'all']),
    chart: z.enum(['spending', 'balance']),
    currency: z.string().length(3),
    period: z.string().regex(/^\d{4}(-\d{2})?$/),
  }),
  loader: ({ context }) =>
    Promise.all([context.prefetch.query('holdings', undefined), context.prefetch.pages('attention', undefined), context.prefetch.query('monthlyHistory', { months: HISTORY_MONTHS })]),
  component: OverviewPage,
})

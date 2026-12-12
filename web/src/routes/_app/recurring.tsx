import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'
import { linkSearch, searchTextParam } from '@/lib/routing/search'
import { RecurringPage } from '@/features/recurring/components/RecurringPage'
import { recurringFilters } from '@/features/recurring/data/mappers'

export const Route = createFileRoute('/_app/recurring')({
  validateSearch: linkSearch({ q: searchTextParam, show: z.enum(recurringFilters) }),
  component: RecurringPage,
})

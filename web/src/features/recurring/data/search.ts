import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'

export const recurringSheetSearch = linkSearch({ recurringSheet: z.string().uuid() })

import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'

export const connectSheetSearch = linkSearch({ connectSheet: z.literal(true) })

import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'

export const syncsSheetSearch = linkSearch({ syncsSheet: z.literal(true) })

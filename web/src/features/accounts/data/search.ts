import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'

export const accountSheetSearch = linkSearch({ accountSheet: z.string().uuid() })

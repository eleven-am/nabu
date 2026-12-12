import { z } from 'zod'
import { linkSearch } from '@/lib/routing/search'

export const tabSheetSearch = linkSearch({ tabSheet: z.string().uuid() })

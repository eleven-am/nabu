import { linkSearch, payeeKeyParam } from '@/lib/routing/search'

export const payeeSearch = linkSearch({ payeeSheet: payeeKeyParam })

export type PayeeSearch = ReturnType<typeof payeeSearch.parse>

import { describe, expect, it, vi } from 'vitest'
import { filterOf } from '@/features/transactions/data/search'
import { FEED_PAGE_SIZE } from '@/lib/data/limits'
import { Route } from './transactions'

describe('the transactions route', () => {
  it('warms the first page of the current filter without making the page wait for it', () => {
    const pages = vi.fn(() => new Promise<never>(() => undefined))
    const loader = Route.options.loader as unknown as (input: unknown) => unknown

    const loaded = loader({ context: { prefetch: { pages } }, location: { search: { q: 'lidl', payeeSheet: 'aldi' } } })

    expect(loaded).toBeUndefined()
    expect(pages).toHaveBeenCalledWith('transactions', { filter: filterOf({ q: 'lidl' }), take: FEED_PAGE_SIZE })
  })

  it('drops a link value it cannot read instead of failing the page', () => {
    const search = Route.options.validateSearch as unknown as { parse: (input: unknown) => unknown }

    expect(search.parse({ account: 'not-an-account', direction: 'sideways', min: '12', q: 'g'.repeat(81) })).toEqual({ min: '12' })
  })

  it('searches the text in q, the same name the recurring page uses', () => {
    const search = Route.options.validateSearch as unknown as { parse: (input: unknown) => { q?: string } }

    const parsed = search.parse({ q: 'lidl' })
    expect(parsed).toEqual({ q: 'lidl' })
    expect(filterOf(parsed).text).toBe('lidl')
  })
})

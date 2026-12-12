import { describe, expect, it } from 'vitest'
import { Route } from './recurring'

describe('the recurring route', () => {
  it('shows every group when the link carries a filter it does not know', () => {
    const search = Route.options.validateSearch as unknown as { parse: (input: unknown) => unknown }

    expect(search.parse({ show: 'soon', q: 'gym' })).toEqual({ q: 'gym' })
    expect(search.parse({ show: 'maybe' })).toEqual({ show: 'maybe' })
  })

  it('drops a search that is too long or not text instead of failing the page', () => {
    const search = Route.options.validateSearch as unknown as { parse: (input: unknown) => unknown }

    expect(search.parse({ q: 'g'.repeat(81), show: 'maybe' })).toEqual({ show: 'maybe' })
    expect(search.parse({ q: 42 })).toEqual({})
  })
})

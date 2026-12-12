import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { InertResizeObserver } from '@/testing/resizeObserver'
import { SEARCH_TEXT_LIMIT, searchTextParam } from '@/lib/routing/search'
import { SearchBar } from './SearchBar'

describe('SearchBar', () => {
  beforeEach(() => vi.stubGlobal('ResizeObserver', InertResizeObserver))

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('stops typing at the longest search the address bar accepts', () => {
    render(<SearchBar value="" onChange={() => undefined} placeholder="Search payees" />)

    const input = screen.getByLabelText<HTMLInputElement>('Search payees')
    expect(input.maxLength).toBe(SEARCH_TEXT_LIMIT)
    expect(searchTextParam.safeParse('g'.repeat(input.maxLength)).success).toBe(true)
    expect(searchTextParam.safeParse('g'.repeat(input.maxLength + 1)).success).toBe(false)
  })
})

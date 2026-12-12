import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { LoadMore } from './LoadMore'

class NeverVisible {
  observe() {}
  disconnect() {}
}

beforeEach(() => {
  vi.stubGlobal('IntersectionObserver', NeverVisible)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('the end-of-list marker', () => {
  it('takes no room while it has nothing to say', () => {
    const { container } = render(<LoadMore hasMore={true} loading={false} onLoad={vi.fn()} endLabel="" />)

    expect(container.firstElementChild?.className).toBe('h-px')
    expect(container.textContent).toBe('')
  })

  it('takes no room at the end of a list without an end label', () => {
    const { container } = render(<LoadMore hasMore={false} loading={false} onLoad={vi.fn()} endLabel="" />)

    expect(container.firstElementChild?.className).toBe('h-px')
  })

  it('shows loading and the end label with room around them', () => {
    render(<LoadMore hasMore={true} loading={true} onLoad={vi.fn()} endLabel="" />)
    expect(screen.getByText('Loading…').className).toMatch(/\bpy-8\b/)
    cleanup()

    render(<LoadMore hasMore={false} loading={false} onLoad={vi.fn()} endLabel="That is everything." />)
    expect(screen.getByText('That is everything.').className).toMatch(/\bpy-8\b/)
  })
})

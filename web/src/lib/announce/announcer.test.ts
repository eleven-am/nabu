import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { announcer, type Announcement } from './announcer'

interface Observed {
  current: Announcement | null
  leaving: boolean
}

let observed: Observed = { current: null, leaving: false }
let stopObserving: () => void = () => {}

function stubReducedMotion(reduced: boolean) {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: reduced, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
}

function announce(text: string) {
  let id = -1
  const stop = announcer.on('announced', (announcement) => {
    id = announcement.id
  })
  announcer.say(text)
  stop()
  return id
}

describe('announcer exit', () => {
  beforeEach(() => {
    stopObserving = announcer.subscribe((state) => {
      observed = state
    })
  })

  afterEach(() => {
    stopObserving()
    announcer.reset()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('keeps a dismissed announcement on screen as leaving until its exit settles', () => {
    stubReducedMotion(false)
    const id = announce('Syncing your banks')

    announcer.dismiss(id)
    expect(observed.current?.id).toBe(id)
    expect(observed.leaving).toBe(true)

    announcer.settle(id)
    expect(observed.current).toBeNull()
    expect(observed.leaving).toBe(false)
  })

  it('removes a dismissed announcement at once when motion is reduced', () => {
    stubReducedMotion(true)
    const id = announce('Syncing your banks')

    announcer.dismiss(id)

    expect(observed.current).toBeNull()
  })

  it('times out into the leaving state rather than vanishing', () => {
    stubReducedMotion(false)
    vi.useFakeTimers()
    announce('Test email sent')

    vi.advanceTimersByTime(4000)

    expect(observed.current).not.toBeNull()
    expect(observed.leaving).toBe(true)
  })

  it('ignores a stale settle after a newer announcement arrived', () => {
    stubReducedMotion(false)
    const first = announce('First')
    announcer.dismiss(first)
    announce('Second')

    announcer.settle(first)

    expect(observed.current?.text).toBe('Second')
    expect(observed.leaving).toBe(false)
  })
})

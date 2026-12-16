import { beforeEach, describe, expect, it, vi } from 'vitest'
import { gateRecovered, reloadForGate, reloadForGateAgain } from './gate'

const navigation = vi.hoisted(() => ({ reloadPage: vi.fn() }))
vi.mock('./navigation', () => navigation)

beforeEach(() => {
  window.sessionStorage.clear()
  navigation.reloadPage.mockReset()
})

describe('reloading for the gateway', () => {
  it('reloads once and refuses a second automatic reload', () => {
    expect(reloadForGate()).toBe(true)
    expect(reloadForGate()).toBe(false)
    expect(navigation.reloadPage).toHaveBeenCalledTimes(1)
  })

  it('allows another automatic reload after a session is established', () => {
    reloadForGate()
    gateRecovered()

    expect(reloadForGate()).toBe(true)
    expect(navigation.reloadPage).toHaveBeenCalledTimes(2)
  })

  it('reloads when asked to by hand even after an automatic reload', () => {
    reloadForGate()

    reloadForGateAgain()

    expect(navigation.reloadPage).toHaveBeenCalledTimes(2)
  })
})

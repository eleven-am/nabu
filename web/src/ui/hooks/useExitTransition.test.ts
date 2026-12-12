import type { AnimationEvent } from 'react'
import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useExitTransition } from './useExitTransition'

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => false }))

function ownAnimationEnd() {
  const element = {}
  return { target: element, currentTarget: element } as unknown as AnimationEvent
}

function leaving() {
  const onClose = vi.fn()
  const hook = renderHook(({ open }) => useExitTransition(open, onClose), { initialProps: { open: true } })
  act(() => hook.result.current.requestClose())
  act(() => hook.result.current.onAnimationEnd(ownAnimationEnd()))
  return { hook, onClose }
}

describe('a sheet leaving', () => {
  it('asks its owner to close once the exit animation ends, and stays on its way out until the owner hides it', () => {
    const { hook, onClose } = leaving()

    expect(onClose).toHaveBeenCalledTimes(1)
    expect(hook.result.current.closing).toBe(true)
  })

  it('is ready to slide in again once its owner has hidden it', () => {
    const { hook } = leaving()

    hook.rerender({ open: false })
    hook.rerender({ open: true })

    expect(hook.result.current.closing).toBe(false)
  })
})

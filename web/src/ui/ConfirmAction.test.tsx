import { act, cleanup, fireEvent, render, renderHook, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ConfirmAction } from './ConfirmAction'
import { useConfirmation } from './hooks/useConfirmation'

afterEach(cleanup)

function renderRemove(onConfirm = vi.fn()) {
  render(<ConfirmAction action="Remove" subject="Food" question="Remove Food?" onConfirm={onConfirm} />)
  fireEvent.click(screen.getByRole('button', { name: 'Remove Food' }))
  return onConfirm
}

describe('ConfirmAction', () => {
  it('returns focus to the trigger after confirming instead of dropping it on the page', () => {
    const onConfirm = renderRemove()

    fireEvent.click(screen.getByRole('button', { name: 'Remove Food' }))

    expect(onConfirm).toHaveBeenCalledOnce()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Remove Food' }))
  })

  it('returns focus to the trigger after cancelling', () => {
    renderRemove()

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Remove Food' }))
  })

  it('asks for focus back only until the trigger has it, so a later remount does not steal focus', () => {
    const { result } = renderHook(() => useConfirmation(() => undefined))

    act(() => result.current.cancel())
    expect(result.current.refocusTrigger).toBe(true)
    act(() => result.current.settle())

    expect(result.current.refocusTrigger).toBe(false)
  })
})

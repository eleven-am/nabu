import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Sheet } from './Sheet'
import { SheetHost } from './SheetHost'
import { sheetRegistry } from './sheetRegistry'

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))

afterEach(cleanup)

function sheetTitled(title: string) {
  return function TestSheet() {
    const [open, setOpen] = useState(true)
    return (
      <Sheet title={title} open={open} onClose={() => setOpen(false)}>
        <p>{title}</p>
      </Sheet>
    )
  }
}

describe('SheetHost', () => {
  it('stacks a transaction over the payee whatever order they register in, and closing the top leaves the payee open', () => {
    sheetRegistry.register('transaction', sheetTitled('Coffee on Monday'))
    sheetRegistry.register('payee', sheetTitled('Lidl'))
    render(<SheetHost />)

    const [bottom, top] = screen.getAllByRole('dialog')
    expect(bottom?.getAttribute('aria-label')).toBe('Lidl')
    expect(top?.getAttribute('aria-label')).toBe('Coffee on Monday')

    fireEvent.keyDown(screen.getByRole('dialog', { name: 'Coffee on Monday' }), { key: 'Escape' })

    expect(screen.queryByRole('dialog', { name: 'Coffee on Monday' })).toBeNull()
    expect(screen.getByRole('dialog', { name: 'Lidl' })).toBeTruthy()
  })
})

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Sheet } from './Sheet'

afterEach(cleanup)

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))

function Harness({ dismissible = true }: { dismissible?: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        Open
      </button>
      <Sheet title="Details" open={open} onClose={() => setOpen(false)} dismissible={dismissible} heading>
        <input aria-label="Name" />
        <button type="button">Save</button>
      </Sheet>
    </>
  )
}

function SwappingHarness() {
  const [saved, setSaved] = useState(false)
  return (
    <Sheet title="Details" open onClose={() => undefined} heading>
      {saved ? <p>Saved</p> : <button type="button" onClick={() => setSaved(true)}>Save</button>}
    </Sheet>
  )
}

function openSheet() {
  const opener = screen.getByRole('button', { name: 'Open' })
  opener.focus()
  fireEvent.click(opener)
  return { opener, dialog: screen.getByRole('dialog', { name: 'Details' }) }
}

describe('Sheet', () => {
  it('moves focus inside when it opens', () => {
    render(<Harness />)
    const { dialog } = openSheet()
    expect(dialog.contains(document.activeElement)).toBe(true)
  })

  it('keeps Tab and Shift+Tab inside the sheet', () => {
    render(<Harness />)
    const { dialog } = openSheet()
    const close = screen.getByRole('button', { name: 'Close' })
    const save = screen.getByRole('button', { name: 'Save' })
    save.focus()
    fireEvent.keyDown(save, { key: 'Tab' })
    expect(document.activeElement).toBe(close)
    fireEvent.keyDown(close, { key: 'Tab', shiftKey: true })
    expect(document.activeElement).toBe(save)
    expect(dialog.contains(document.activeElement)).toBe(true)
  })

  it('closes on Escape and gives focus back to what opened it', () => {
    render(<Harness />)
    const { opener, dialog } = openSheet()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(document.activeElement).toBe(opener)
  })

  it('stays open while it cannot be dismissed', () => {
    render(<Harness dismissible={false} />)
    const { dialog } = openSheet()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(screen.getByRole('dialog', { name: 'Details' })).toBeTruthy()
    expect((screen.getByRole('button', { name: 'Close' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('keeps focus inside when the focused control is replaced', async () => {
    render(<SwappingHarness />)
    const dialog = screen.getByRole('dialog', { name: 'Details' })
    const save = screen.getByRole('button', { name: 'Save' })
    save.focus()
    fireEvent.click(save)
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true))
  })
})

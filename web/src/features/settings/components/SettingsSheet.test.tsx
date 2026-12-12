import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SettingsSheet } from './SettingsSheet'

const sheet = vi.hoisted(() => ({ view: {} as Record<string, unknown> }))

vi.mock('../hooks/useSettingsSheetViewModel', () => ({ useSettingsSheetViewModel: () => sheet.view }))
vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))

const base = { open: true, kind: 'apiKey', title: 'New API key', name: 'laptop', scope: 'read', days: '90', palette: [], busy: false, dismissible: true, canSave: true, secret: null, emailed: false, failure: null, edit: vi.fn(), close: vi.fn(), submit: vi.fn() }

describe('SettingsSheet', () => {
  afterEach(cleanup)

  it('keeps focus inside the sheet when the created key replaces the form', () => {
    sheet.view = base
    const { rerender } = render(<SettingsSheet />)
    screen.getByRole('button', { name: 'Create' }).focus()

    sheet.view = { ...base, secret: 'nb_1_secret' }
    rerender(<SettingsSheet />)

    expect(screen.getByRole('dialog').contains(document.activeElement)).toBe(true)
  })

  it('says the invite is being sent only when the server queued the email', () => {
    const invite = { ...base, kind: 'invite', email: 'friend@example.test', secret: 'K7Q2-MX' }
    sheet.view = { ...invite, emailed: true }
    const { rerender } = render(<SettingsSheet />)
    expect(screen.getByText("We're sending it to friend@example.test.")).toBeTruthy()

    sheet.view = { ...invite, emailed: false }
    rerender(<SettingsSheet />)
    expect(screen.queryByText(/sending it to/)).toBeNull()
  })
})

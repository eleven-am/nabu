import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { settingsSheet } from '../state/sheet'
import { SettingsSheet } from './SettingsSheet'

const server = vi.hoisted(() => ({ changePassword: vi.fn(() => Promise.resolve(true)) }))

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => () => Promise.resolve() }))
vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))
vi.mock('@/lib/data/hooks', () => ({
  useNabuQuery: () => ({ isPending: false, isSuccess: false, data: undefined }),
  useNabuEveryPage: () => ({ isPending: false, isError: false, error: null, data: undefined, isPlaceholderData: false }),
  useNabuMutation: (name: string) => ({ mutateAsync: name === 'changePassword' ? server.changePassword : vi.fn(), isPending: false }),
}))

function type(label: RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

beforeEach(() => {
  sheetAddressInMemory()
  act(() => settingsSheet.follow('password'))
})

afterEach(() => {
  cleanup()
  act(() => settingsSheet.follow(null))
  server.changePassword.mockClear()
})

describe('change password confirmation', () => {
  it('refuses to save until the confirmation matches, then sends the new password once', async () => {
    render(<SettingsSheet />)
    type(/^Current password/, 'old horse battery')
    type(/^New password/, 'correct horse battery')
    type(/^Confirm new password/, 'correct horse batteyr')

    expect(screen.getByRole('alert').textContent).toBe("The passwords don't match.")
    expect(screen.getByRole('button', { name: 'Save' }).hasAttribute('disabled')).toBe(true)
    fireEvent.submit(screen.getByRole('button', { name: 'Save' }).closest('form') as HTMLFormElement)
    expect(server.changePassword).not.toHaveBeenCalled()

    type(/^Confirm new password/, 'correct horse battery')
    expect(screen.queryByRole('alert')).toBeNull()
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await Promise.resolve()
    })
    expect(server.changePassword).toHaveBeenCalledTimes(1)
    expect(server.changePassword).toHaveBeenCalledWith({ currentPassword: 'old horse battery', newPassword: 'correct horse battery' })
  })
})

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { setupForm } from '../state/setupForm'
import { SetupPage } from './SetupPage'

const setup = vi.hoisted(() => ({ signUp: vi.fn(() => Promise.resolve()) }))

vi.mock('@tanstack/react-router', () => ({
  getRouteApi: () => ({ useSearch: () => ({ step: 'account' }) }),
  useNavigate: () => () => Promise.resolve(),
}))
vi.mock('@/lib/data/hooks', () => ({ useNabuMutation: () => ({ mutateAsync: () => Promise.resolve(true), isPending: false }) }))
vi.mock('@/lib/session/session', () => ({ useSessionActions: () => ({ signUp: setup.signUp }) }))

function type(label: RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

afterEach(() => {
  cleanup()
  act(() => setupForm.edit({ email: '', username: '', password: '', confirmation: '' }))
  setup.signUp.mockClear()
})

describe('first setup password confirmation', () => {
  it('refuses to create the admin until the confirmation matches, then sends the password once', async () => {
    const { container } = render(<SetupPage />)
    type(/^Email/, 'ada@example.test')
    type(/^Username/, 'ada')
    type(/^Password/, 'correct horse battery')
    type(/^Confirm new password/, 'correct horse batteyr')

    expect(screen.getByRole('alert').textContent).toBe("The passwords don't match.")
    expect(screen.getByRole('button', { name: 'Create admin' }).hasAttribute('disabled')).toBe(true)
    fireEvent.submit(container.querySelector('form') as HTMLFormElement)
    expect(setup.signUp).not.toHaveBeenCalled()

    type(/^Confirm new password/, 'correct horse battery')
    expect(screen.queryByRole('alert')).toBeNull()
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Create admin' }))
      await Promise.resolve()
    })
    expect(setup.signUp).toHaveBeenCalledTimes(1)
    expect(setup.signUp).toHaveBeenCalledWith('ada@example.test', 'ada', 'correct horse battery', null)
  })
})

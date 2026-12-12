import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { AnchorHTMLAttributes, ComponentType } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { credentialsForm } from '../state/CredentialsForm'
import { AuthPage } from './AuthPage'

const auth = vi.hoisted(() => ({ signUp: vi.fn(() => Promise.resolve()), session: { status: 'signedOut', viewer: null } }))

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => () => Promise.resolve(),
  createLink: (Anchor: ComponentType<AnchorHTMLAttributes<HTMLAnchorElement>>) => (props: { to: string }) => <Anchor href={props.to} />,
}))
vi.mock('./Horizon', () => ({ Horizon: () => null }))
vi.mock('@/lib/data/hooks', () => ({ useNabuQuery: () => ({ isPending: false, data: undefined }) }))
vi.mock('@/lib/session/session', () => ({ useSessionActions: () => ({ signIn: vi.fn(), signUp: auth.signUp }), useSessionState: <T,>(select: (state: typeof auth.session) => T) => select(auth.session) }))

function type(label: RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

afterEach(() => {
  cleanup()
  act(() => credentialsForm.clear())
  auth.signUp.mockClear()
  auth.session.status = 'signedOut'
})

describe('the sign-in page after a session ends', () => {
  it('says the session ended instead of showing a failure', () => {
    auth.session.status = 'expired'

    render(<AuthPage mode="signIn" />)

    expect(screen.getByText('Your session ended. Sign in again.')).toBeTruthy()
    expect(screen.queryByText(/Something went wrong/)).toBeNull()
  })

  it('says nothing to a visitor who simply is not signed in', () => {
    render(<AuthPage mode="signIn" />)

    expect(screen.queryByText('Your session ended. Sign in again.')).toBeNull()
  })
})

describe('sign-up password confirmation', () => {
  it('refuses to create the account until the confirmation matches, then sends the password once', async () => {
    const { container } = render(<AuthPage mode="signUp" />)
    type(/^Email/, 'ada@example.test')
    type(/^Username/, 'ada')
    type(/^Password/, 'correct horse battery')
    type(/^Confirm new password/, 'correct horse batteyr')

    expect(screen.getByRole('alert').textContent).toBe("The passwords don't match.")
    expect(screen.getByRole('button', { name: 'Create account' }).hasAttribute('disabled')).toBe(true)
    fireEvent.submit(container.querySelector('form') as HTMLFormElement)
    expect(auth.signUp).not.toHaveBeenCalled()

    type(/^Confirm new password/, 'correct horse battery')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByLabelText(/^Confirm new password/).getAttribute('autocomplete')).toBe('new-password')
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
      await Promise.resolve()
    })
    expect(auth.signUp).toHaveBeenCalledTimes(1)
    expect(auth.signUp).toHaveBeenCalledWith('ada@example.test', 'ada', 'correct horse battery', null)
  })
})

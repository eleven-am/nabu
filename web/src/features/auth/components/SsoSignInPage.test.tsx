import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SetupStatus } from '@/lib/contract/types'
import { ssoNotice } from '../state/SsoNotice'
import { SsoSignInPage } from './SsoSignInPage'

const harness = vi.hoisted(() => ({ session: { status: 'signedOut' } }))
const navigation = vi.hoisted(() => ({ leaveTo: vi.fn() }))

vi.mock('./Horizon', () => ({ Horizon: () => null }))
vi.mock('@/lib/session/navigation', () => navigation)
vi.mock('@/lib/session/session', () => ({ useSessionState: <T,>(select: (state: typeof harness.session) => T) => select(harness.session) }))
vi.mock('@/features/legal/components/LegalNote', () => ({ LegalNote: () => null }))

const setup: SetupStatus = { needsAdmin: false, mailConfigured: true, authMode: 'oidc', signInUrl: 'https://nabu.example/v1/auth/oidc/start', signOutUrl: null, providerName: 'Authentik' }

afterEach(() => {
  cleanup()
  act(() => ssoNotice.clear())
  harness.session.status = 'signedOut'
  navigation.leaveTo.mockReset()
})

describe('the identity provider sign-in page', () => {
  it('shows nothing but the provider button when nothing went wrong', () => {
    render(<SsoSignInPage setup={setup} />)

    expect(screen.getByRole('button', { name: 'Sign in with Authentik' })).toBeTruthy()
    expect(screen.queryByRole('status')).toBeNull()
  })

  it.each([
    ['invalid_state', 'That sign-in attempt expired or did not start here. Try again.'],
    ['provider_denied', 'Your identity provider did not let you in. Try again, or ask its administrator.'],
    ['access_refused', "Your account isn't allowed to use nabu. Ask the administrator to add you."],
    ['sign_in_failed', 'Signing in did not work. Try again in a moment.'],
  ] as const)('words the %s error for a person', (code, text) => {
    act(() => ssoNotice.show(code))

    render(<SsoSignInPage setup={setup} />)

    expect(screen.getByRole('status').textContent).toBe(text)
  })

  it('says the session ended after a session ends', () => {
    harness.session.status = 'expired'

    render(<SsoSignInPage setup={setup} />)

    expect(screen.getByRole('status').textContent).toBe('Your session ended. Sign in again.')
  })

  it('clears the error and leaves for the provider when the button is pressed', () => {
    act(() => ssoNotice.show('access_refused'))
    render(<SsoSignInPage setup={setup} />)

    fireEvent.click(screen.getByRole('button', { name: 'Sign in with Authentik' }))

    expect(navigation.leaveTo).toHaveBeenCalledWith('https://nabu.example/v1/auth/oidc/start')
    expect(screen.queryByRole('status')).toBeNull()
  })
})

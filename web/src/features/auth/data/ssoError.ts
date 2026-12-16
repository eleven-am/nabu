import { z } from 'zod'

const messages = {
  invalid_state: 'That sign-in attempt expired or did not start here. Try again.',
  provider_denied: 'Your identity provider did not let you in. Try again, or ask its administrator.',
  access_refused: "Your account isn't allowed to use nabu. Ask the administrator to add you.",
  sign_in_failed: 'Signing in did not work. Try again in a moment.',
} as const

export type SsoError = keyof typeof messages

export const ssoErrorParam = z.enum(Object.keys(messages) as [SsoError, ...SsoError[]])

export function ssoErrorText(error: SsoError) {
  return messages[error]
}

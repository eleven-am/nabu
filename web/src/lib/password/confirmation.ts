export interface PasswordConfirmation {
  matches: boolean
  mismatch: string | null
}

export function confirmationOf(password: string, confirmation: string): PasswordConfirmation {
  const matches = password === confirmation
  return { matches, mismatch: matches || confirmation === '' ? null : "The passwords don't match." }
}

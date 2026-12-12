export interface Credentials {
  username: string
  password: string
}

function required(name: string): string {
  const value = process.env[name]
  if (!value) throw new Error(`${name} must be provided by the e2e harness`)
  return value
}

export const admin: Credentials = { username: required('E2E_ADMIN_USERNAME'), password: required('E2E_ADMIN_PASSWORD') }

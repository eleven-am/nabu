import type { MailSecurity } from '@/lib/contract/types'
import type { Mutations } from '@/lib/data/operations'

export interface MailServerValues {
  host: string
  port: string
  security: MailSecurity
  smtpUser: string
  smtpPassword: string
  fromAddress: string
  passwordSet: boolean
}

export function mailSettingsInputOf(values: Omit<MailServerValues, 'passwordSet'>): Mutations['updateMailSettings']['variables'] {
  return {
    host: values.host,
    port: Number(values.port),
    username: values.smtpUser,
    password: values.smtpPassword === '' ? null : values.smtpPassword,
    fromAddress: values.fromAddress,
    security: values.security,
  }
}

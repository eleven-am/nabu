import { describe, expect, it } from 'vitest'
import { mailSettingsInputOf } from './mailSettings'

const values = { host: 'smtp.example.com', port: '587', security: 'starttls' as const, smtpUser: 'nabu', smtpPassword: '', fromAddress: 'nabu@example.com' }

describe('mail settings input', () => {
  it('keeps the saved password when none was typed, from setup and from settings alike', () => {
    expect(mailSettingsInputOf(values)).toEqual({ host: 'smtp.example.com', port: 587, username: 'nabu', password: null, fromAddress: 'nabu@example.com', security: 'starttls' })
  })

  it('sends a typed password', () => {
    expect(mailSettingsInputOf({ ...values, smtpPassword: 'secret' }).password).toBe('secret')
  })
})

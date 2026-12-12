import type { BankingCredential, Category, MailSettingsView, Uuid, Viewer } from '@/lib/contract/types'
import type { SettingsSeed, SettingsSheetState } from '../state/sheet'

export interface SavedSettings {
  categories: Category[] | undefined
  viewer: Viewer | null | undefined
  mail: MailSettingsView | null | undefined
  credentials: BankingCredential[] | undefined
}

function categorySeedOf(categoryId: Uuid | null, categories: Category[] | undefined): SettingsSeed | null {
  if (categoryId === null) return {}
  const category = categories?.find((candidate) => candidate.id === categoryId)
  return category ? { original: { name: category.name, color: category.color }, name: category.name, color: category.color } : null
}

function mailSeedOf(mail: MailSettingsView | null | undefined): SettingsSeed | null {
  if (mail === undefined) return null
  if (mail === null) return {}
  return { host: mail.host, port: String(mail.port), smtpUser: mail.username, fromAddress: mail.fromAddress, security: mail.security, passwordSet: mail.passwordSet }
}

export function settingsSeedOf(kind: SettingsSheetState['kind'], categoryId: Uuid | null, saved: SavedSettings): SettingsSeed | null {
  switch (kind) {
    case 'category':
      return categorySeedOf(categoryId, saved.categories)
    case 'credentials':
      return saved.credentials === undefined ? null : { appId: saved.credentials[0]?.appID ?? '' }
    case 'email':
      return saved.viewer === undefined ? null : { email: saved.viewer?.email ?? '' }
    case 'mail':
      return mailSeedOf(saved.mail)
    default:
      return {}
  }
}

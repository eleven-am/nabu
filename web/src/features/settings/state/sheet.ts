import { session } from '@/lib/session/session'
import { sheetRoute } from '@/ui/sheetRoute'
import { SavingSheet, idle, type ActionState } from '@/ui/state/actionSheet'
import type { CategoryColor, MailSecurity, Scope, Uuid } from '@/lib/contract/types'
import type { SettingsForm, SettingsTarget } from '../data/search'

export type SheetKind = 'none' | 'category' | 'apiKey' | 'invite' | 'credentials' | 'password' | 'email' | 'mail' | 'logos' | 'descriptor'

export interface SettingsSheetState extends ActionState {
  kind: SheetKind
  categoryId: Uuid | null
  original: { name: string; color: CategoryColor } | null
  name: string
  color: CategoryColor
  scope: Scope
  days: string
  appId: string
  pem: string
  currentPassword: string
  newPassword: string
  confirmPassword: string
  email: string
  host: string
  port: string
  smtpUser: string
  smtpPassword: string
  fromAddress: string
  security: MailSecurity
  passwordSet: boolean
  logoKey: string
  descriptorKey: string
  secret: string | null
  emailed: boolean
  seeded: boolean
}

export type SettingsSeed = Partial<Pick<SettingsSheetState, 'original' | 'name' | 'color' | 'appId' | 'email' | 'host' | 'port' | 'smtpUser' | 'fromAddress' | 'security' | 'passwordSet'>>

export type SettingsEdit = Partial<Pick<SettingsSheetState, 'name' | 'color' | 'scope' | 'days' | 'appId' | 'pem' | 'currentPassword' | 'newPassword' | 'confirmPassword' | 'email' | 'host' | 'port' | 'smtpUser' | 'smtpPassword' | 'fromAddress' | 'security' | 'logoKey' | 'descriptorKey'>>

const initial: SettingsSheetState = {
  ...idle,
  kind: 'none',
  categoryId: null,
  original: null,
  name: '',
  color: 'olive',
  scope: 'read',
  days: '90',
  appId: '',
  pem: '',
  currentPassword: '',
  newPassword: '',
  confirmPassword: '',
  email: '',
  host: '',
  port: '587',
  smtpUser: '',
  smtpPassword: '',
  fromAddress: '',
  security: 'starttls',
  passwordSet: false,
  logoKey: '',
  descriptorKey: '',
  secret: null,
  emailed: false,
  seeded: false,
}

const formKinds: Record<SettingsForm, Exclude<SheetKind, 'none'>> = {
  newCategory: 'category',
  apiKey: 'apiKey',
  invite: 'invite',
  credentials: 'credentials',
  password: 'password',
  email: 'email',
  mail: 'mail',
  logos: 'logos',
  descriptor: 'descriptor',
}

function shownFor(target: string | null): Pick<SettingsSheetState, 'kind' | 'categoryId'> {
  if (target === null) return { kind: 'none', categoryId: null }
  if (Object.hasOwn(formKinds, target)) return { kind: formKinds[target as SettingsForm], categoryId: null }
  return { kind: 'category', categoryId: target as Uuid }
}

class SettingsSheet extends SavingSheet<SettingsSheetState> {
  follow(target: string | null) {
    const shown = shownFor(target)
    if (shown.kind === this.state.kind && shown.categoryId === this.state.categoryId) return
    this.show({ ...initial, ...shown, days: shown.kind === 'invite' ? '7' : initial.days })
  }

  open(target: SettingsTarget) {
    this.follow(target)
    sheetRoute.open('settings', target)
  }

  edit(patch: SettingsEdit, saved: SettingsSeed) {
    this.updateState({ ...(this.state.seeded ? {} : saved), ...patch, seeded: true, failure: null })
  }

  reveal(secret: string, emailed = false) {
    this.updateState({ secret, emailed, failure: null })
  }

  close() {
    this.follow(null)
    sheetRoute.close('settings')
  }

  protected afterSuccess() {
    this.close()
  }
}

export const settingsSheet = new SettingsSheet(initial)
session.scope(settingsSheet)
export const useSettingsSheetState = settingsSheet.createStateHook()
export const useSettingsSheetActions = settingsSheet.createActionsHook('open', 'edit', 'reveal', 'close', 'submit', 'submitSaying')

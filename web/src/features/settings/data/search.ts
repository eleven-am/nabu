import { z } from 'zod'
import type { Uuid } from '@/lib/contract/types'
import { linkSearch } from '@/lib/routing/search'

export const settingsForms = ['newCategory', 'apiKey', 'invite', 'credentials', 'password', 'email', 'mail', 'logos', 'descriptor'] as const

export type SettingsForm = (typeof settingsForms)[number]

export type SettingsTarget = SettingsForm | Uuid

export const settingsSheetSearch = linkSearch({ settingsSheet: z.union([z.enum(settingsForms), z.string().uuid()]) })

import type { ComponentType } from 'react'
import { Notifier } from '@eleven-am/notifier'

export type SheetKind = 'settings' | 'connect' | 'syncs' | 'account' | 'payee' | 'recurring' | 'tab' | 'transaction'

export const sheetStackOrder: readonly SheetKind[] = ['settings', 'connect', 'syncs', 'account', 'payee', 'recurring', 'tab', 'transaction']

export type RegisteredSheets = Partial<Record<SheetKind, ComponentType>>

class SheetRegistry extends Notifier<RegisteredSheets> {
  register(kind: SheetKind, sheet: ComponentType) {
    this.updateState({ [kind]: sheet })
  }
}

export const sheetRegistry = new SheetRegistry({})
export const useRegisteredSheets = sheetRegistry.createStateHook()

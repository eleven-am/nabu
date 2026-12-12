import type { AnyRouter } from '@tanstack/react-router'
import { sheetStackOrder, type SheetKind } from './sheetRegistry'

export type SheetParam = `${SheetKind}Sheet`

export type SheetValue = string | true

type SheetSearch = Partial<Record<SheetParam, SheetValue>>

type SheetNavigator = Pick<AnyRouter, 'navigate'>

export function sheetParamOf(kind: SheetKind): SheetParam {
  return `${kind}Sheet`
}

export function openedSearch<Search extends object>(previous: Search, kind: SheetKind, value: SheetValue): Search {
  const covered = sheetStackOrder.slice(sheetStackOrder.indexOf(kind) + 1)
  const cleared: SheetSearch = Object.fromEntries(covered.map((above) => [sheetParamOf(above), undefined]))
  return { ...previous, ...cleared, [sheetParamOf(kind)]: value }
}

export function closedSearch<Search extends object>(previous: Search, kind: SheetKind): Search {
  return { ...previous, [sheetParamOf(kind)]: undefined }
}

class SheetRoute {
  #navigator: SheetNavigator | null = null

  attach(navigator: SheetNavigator) {
    this.#navigator = navigator
  }

  open(kind: SheetKind, value: SheetValue) {
    this.#go((previous) => openedSearch(previous, kind, value), false)
  }

  swap(kind: SheetKind, value: SheetValue) {
    this.#go((previous) => openedSearch(previous, kind, value), true)
  }

  close(kind: SheetKind) {
    this.#go((previous) => closedSearch(previous, kind), true)
  }

  #go(search: (previous: SheetSearch) => SheetSearch, replace: boolean) {
    const navigator = this.#navigator
    if (navigator === null) throw new Error('The sheet route has no router attached')
    void navigator.navigate({ to: '.', search: search as never, replace, resetScroll: false })
  }
}

export const sheetRoute = new SheetRoute()

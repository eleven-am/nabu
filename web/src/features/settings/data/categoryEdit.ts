import type { CategoryColor, Uuid } from '@/lib/contract/types'

export interface CategoryDraft {
  categoryId: Uuid
  original: { name: string; color: CategoryColor }
  name: string
  color: CategoryColor
}

export interface CategoryChange {
  id: Uuid
  name?: string
  color?: CategoryColor
}

export function categoryChangeOf(draft: CategoryDraft): CategoryChange {
  return {
    id: draft.categoryId,
    ...(draft.name === draft.original.name ? {} : { name: draft.name }),
    ...(draft.color === draft.original.color ? {} : { color: draft.color }),
  }
}

export function isUnchanged(change: CategoryChange) {
  return change.name === undefined && change.color === undefined
}

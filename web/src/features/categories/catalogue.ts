import type { Category, CategoryColor, Uuid } from '@/lib/contract/types'

export interface CategoryLabel {
  name: string
  color: string
}

export interface CategoryOption extends CategoryLabel {
  id: Uuid
  current: boolean
}

export function colorOf(color: CategoryColor) {
  return `var(--color-cat-${color})`
}

export function byName(categories: readonly Category[]): Category[] {
  return [...categories].sort((a, b) => a.name.localeCompare(b.name))
}

export const uncategorized: CategoryLabel = { name: 'Uncategorised', color: 'var(--color-cat-ash)' }

export function labelOf(category: Category | null): CategoryLabel {
  return category ? { name: category.name, color: colorOf(category.color) } : uncategorized
}

export function categoryOptionsOf(categories: readonly Category[], currentId: Uuid | null): CategoryOption[] {
  return byName(categories).map((category) => ({ id: category.id, name: category.name, color: colorOf(category.color), current: category.id === currentId }))
}

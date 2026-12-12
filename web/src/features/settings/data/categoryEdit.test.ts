import { describe, expect, it } from 'vitest'
import type { Uuid } from '@/lib/contract/types'
import { categoryChangeOf, isUnchanged } from './categoryEdit'

const draft = { categoryId: 'c1' as Uuid, original: { name: 'Pets', color: 'sand' as const }, name: 'Pets', color: 'sand' as const }

describe('category change', () => {
  it('sends only the colour when only the colour changed', () => {
    expect(categoryChangeOf({ ...draft, color: 'olive' })).toEqual({ id: 'c1', color: 'olive' })
  })

  it('sends only the name when only the name changed', () => {
    expect(categoryChangeOf({ ...draft, name: 'Animals' })).toEqual({ id: 'c1', name: 'Animals' })
  })

  it('sends both when both changed and neither when nothing changed', () => {
    expect(categoryChangeOf({ ...draft, name: 'Animals', color: 'olive' })).toEqual({ id: 'c1', name: 'Animals', color: 'olive' })
    expect(categoryChangeOf(draft)).toEqual({ id: 'c1' })
  })
})

describe('unchanged category', () => {
  it('is unchanged only when neither field differs', () => {
    expect(isUnchanged(categoryChangeOf(draft))).toBe(true)
    expect(isUnchanged(categoryChangeOf({ ...draft, color: 'olive' }))).toBe(false)
  })
})

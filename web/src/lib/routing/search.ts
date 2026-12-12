import { z } from 'zod'

export const SEARCH_TEXT_LIMIT = 80
const PAYEE_KEY_LIMIT = 255

export const searchTextParam = z.string().max(SEARCH_TEXT_LIMIT)
export const payeeKeyParam = z.string().min(1).max(PAYEE_KEY_LIMIT)

type DroppedWhenUnreadable<Shape extends Record<string, z.ZodType>> = { [Key in keyof Shape]: z.ZodCatch<z.ZodOptional<Shape[Key]>> }

export function linkSearch<Shape extends Record<string, z.ZodType>>(shape: Shape) {
  const fields = Object.fromEntries(Object.entries(shape).map(([key, field]) => [key, field.optional().catch(undefined)]))
  return z.object(fields as DroppedWhenUnreadable<Shape>)
}

export function replacingSearch<Search>(update: (previous: Search) => Search) {
  return { search: update, replace: true, resetScroll: false } as const
}

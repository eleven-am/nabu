import { z } from 'zod'

const LOCAL_PATH = /^\/(?![/\\])/

export const localPathParam = z.string().regex(LOCAL_PATH)

export function localPathOr(target: string | undefined, fallback: string) {
  return target !== undefined && LOCAL_PATH.test(target) ? target : fallback
}

export function signInHref(returnTo: string) {
  return `/login?redirect=${encodeURIComponent(returnTo)}`
}

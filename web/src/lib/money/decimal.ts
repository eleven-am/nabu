import Big from 'big.js'
import type { DecimalString } from '@/lib/contract/types'

export type Unavailable = { readonly unavailable: true }
export const unavailable: Unavailable = { unavailable: true }

export function isUnavailable(value: DecimalString | Unavailable): value is Unavailable {
  return typeof value === 'object'
}

export function compare(a: DecimalString, b: DecimalString): -1 | 0 | 1 {
  return new Big(a).cmp(b)
}

export function sign(value: DecimalString): -1 | 0 | 1 {
  return new Big(value).cmp(0)
}

export function absolute(value: DecimalString): DecimalString {
  return new Big(value).abs().toFixed() as DecimalString
}

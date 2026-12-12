import type { BankCountry } from '@/lib/contract/types'

export function defaultCountry(countries: BankCountry[]): string | null {
  return countries.find((country) => country.default)?.code ?? null
}

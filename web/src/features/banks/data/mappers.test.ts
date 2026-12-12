import { describe, expect, it } from 'vitest'
import type { BankCountry } from '@/lib/contract/types'
import { defaultCountry } from './mappers'

describe('defaultCountry', () => {
  it('opens on the country the server chose', () => {
    const countries: BankCountry[] = [
      { code: 'DE', name: 'Germany', default: false },
      { code: 'FR', name: 'France', default: true },
    ]

    expect(defaultCountry(countries)).toBe('FR')
  })

  it('has no default when no countries are offered', () => {
    expect(defaultCountry([])).toBeNull()
  })
})

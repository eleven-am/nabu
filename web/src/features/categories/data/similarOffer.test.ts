import { describe, expect, it } from 'vitest'
import type { Category, SimilarPayee } from '@/lib/contract/types'
import { filedSimilarText, toSimilarOffer } from './similarOffer'

function similar(overrides: Partial<SimilarPayee>): SimilarPayee {
  return { payeeKey: 'ps5521', name: 'PS5521', logo: null, category: null, paymentCount: 2, ...overrides }
}

const dining: Category = { id: 'c-dining' as Category['id'], name: 'Dining', color: 'olive', builtinKey: 'dining' }

describe('similar payees offer', () => {
  const chosen = { categoryName: 'Pets' }

  it('offers nothing when there are no similar payees', () => {
    expect(toSimilarOffer([], true, chosen)).toBeNull()
  })

  it('names how many payees would move and what they are filed under now', () => {
    const offer = toSimilarOffer([similar({}), similar({ payeeKey: 'ps7788', name: 'PS7788', category: dining })], true, chosen)

    expect(offer?.headline).toBe('Also file 2 similar payees under Pets?')
    expect(offer?.payees).toEqual([
      { payeeKey: 'ps5521', name: 'PS5521', category: null },
      { payeeKey: 'ps7788', name: 'PS7788', category: 'Dining' },
    ])
  })

  it('names one payee in the singular', () => {
    expect(toSimilarOffer([similar({})], true, chosen)?.headline).toBe('Also file 1 similar payee under Pets?')
  })

  it('offers every similar payee, not only the loaded ones, while more are still unread', () => {
    expect(toSimilarOffer([similar({})], false, chosen)?.headline).toBe('Also file all similar payees under Pets?')
  })

  it('reports how many payees the server filed', () => {
    expect(filedSimilarText(3, chosen)).toBe('Filed 3 similar payees under Pets')
    expect(filedSimilarText(1, chosen)).toBe('Filed 1 similar payee under Pets')
  })

  it('does not claim a filing when nothing was left to file', () => {
    expect(filedSimilarText(0, chosen)).toBe('No similar payees were left to file under Pets')
  })
})

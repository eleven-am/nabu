import { describe, expect, it } from 'vitest'
import { doubtNote, groupedSentence, reasonHint } from './reasons'

describe('category reason hints', () => {
  it('explains every rule an event can be filed by in a short sentence', () => {
    for (const reason of ['bankWording', 'person', 'descriptorCategory', 'cardCategory', 'income'] as const) {
      const hint = reasonHint(reason)
      expect(hint, reason).not.toBeNull()
      expect(hint?.length, reason).toBeLessThan(48)
    }
  })

  it('says nothing for choices the source line already describes', () => {
    for (const reason of ['manual', 'merchantHistory', 'none'] as const) {
      expect(reasonHint(reason), reason).toBeNull()
    }
  })
})

describe('why lines are grouped', () => {
  it('explains each grouping rule from the kind and the rule', () => {
    expect(groupedSentence('purchase', 'cardCopy', 2)).toBe('The card line and the account line are the same purchase')
    expect(groupedSentence('move', 'oneSidedMove', 1)).toBe('Move between your accounts — only one side is in your bank data')
    expect(groupedSentence('refund', 'moneyBack', 1)).toBe('Refund — you paid this payee before')
    expect(groupedSentence('purchase', 'otherMoneyOut', 1)).toBeNull()
  })

  it('says a single line set by a correction was set by you', () => {
    expect(groupedSentence('move', 'correction', 1)).toBe('Move between your accounts, because you said so')
    expect(groupedSentence('purchase', 'correction', 2)).toBe('Grouped this way because you said so')
  })
})

describe('doubt notes', () => {
  it('asks a question for every doubt and says nothing without one', () => {
    expect(doubtNote('none')).toBeNull()
    for (const doubt of ['possibleDuplicate', 'possibleMove', 'otherSideUnknown', 'billOrRefund'] as const) expect(doubtNote(doubt), doubt).not.toBeNull()
  })
})

import type { CategoryReason, EventDoubt, EventKind, GroupReason } from '@/lib/contract/types'

const categoryHints: Record<CategoryReason, string | null> = {
  manual: null,
  merchantHistory: null,
  bankWording: "From the bank's wording",
  person: 'Looks like a payment to a person',
  descriptorCategory: "From the merchant's category",
  cardCategory: "From the card network's merchant code",
  income: 'Money received',
  none: null,
}

export function reasonHint(reason: CategoryReason) {
  return categoryHints[reason]
}

const groupedSentences: Record<GroupReason, string | null> = {
  correction: 'Grouped this way because you said so',
  sameBankId: 'Both lines carry the same bank reference',
  cardCopy: 'The card line and the account line are the same purchase',
  mirroredMove: 'Move between your accounts — both sides found',
  exchange: 'Currency exchange between your accounts',
  returnedDebit: 'A returned direct debit and the payment it returns cancel out',
  oneSidedMove: 'Move between your accounts — only one side is in your bank data',
  moneyBack: 'Refund — you paid this payee before',
  otherMoneyIn: null,
  otherMoneyOut: null,
}

export function groupedSentence(kind: EventKind, groupedBy: GroupReason, lineCount: number) {
  if (groupedBy === 'correction' && lineCount < 2) return kind === 'move' ? 'Move between your accounts, because you said so' : 'Set this way because you said so'
  return groupedSentences[groupedBy]
}

const doubtNotes: Record<EventDoubt, string | null> = {
  none: null,
  possibleDuplicate: 'This might be the same purchase as another line. Merge them if so.',
  possibleMove: 'This might be a move between your accounts. It counts in no total until you decide.',
  otherSideUnknown: 'A move between your accounts, but the other account is unknown. Pick it if you can.',
  billOrRefund: 'Money in on a card: a card bill or a refund? Say which.',
}

export function doubtNote(doubt: EventDoubt) {
  return doubtNotes[doubt]
}

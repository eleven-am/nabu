import type { AccountOption, BankLine, DecimalString, IsoDate, LedgerEvent, Uuid } from '@/lib/contract/types'

export const mainAccount = '00000000-0000-0000-0000-00000000000a' as Uuid
export const savingsAccount = '00000000-0000-0000-0000-00000000000b' as Uuid

export const accountOptions: AccountOption[] = [
  { id: mainAccount, name: 'Main' },
  { id: savingsAccount, name: 'Savings' },
]

export function bankLine(overrides: Partial<BankLine> = {}): BankLine {
  return {
    id: '00000000-0000-0000-0000-0000000000f1' as Uuid,
    accountID: mainAccount,
    accountName: 'Main',
    date: '2026-12-01' as IsoDate,
    amount: '12.34' as DecimalString,
    currency: 'EUR',
    direction: 'debit',
    text: 'CARTE 01/12/26 LIDL',
    ...overrides,
  }
}

export function ledgerEvent(overrides: Partial<LedgerEvent> = {}): LedgerEvent {
  return {
    id: '00000000-0000-0000-0000-000000000001' as Uuid,
    kind: 'purchase',
    moveKind: 'none',
    date: '2026-12-01' as IsoDate,
    amount: '12.34' as DecimalString,
    currency: 'EUR',
    direction: 'debit',
    shownDirection: 'debit',
    accountID: mainAccount,
    accountName: 'Main',
    faceRecordID: '00000000-0000-0000-0000-0000000000f1' as Uuid,
    counterAccountID: null,
    counterAccountName: null,
    counterLabel: '',
    counterAmount: null,
    counterCurrency: null,
    payeeKey: 'lidl',
    payeeName: 'Lidl',
    payeeMerge: null,
    description: 'CARTE 01/12/26 LIDL',
    category: null,
    categoryReason: 'none',
    groupedBy: 'otherMoneyOut',
    doubt: 'none',
    pending: false,
    logo: null,
    recurringOffer: { canMark: true, trackSeparately: null },
    lineCount: 1,
    ...overrides,
  }
}

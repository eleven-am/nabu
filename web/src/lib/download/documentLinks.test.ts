import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import type { IsoDate, Uuid } from '@/lib/contract/types'
import { accountStatementUrl, allAccountsStatementUrl, receiptUrl, tabDocumentUrl } from './documentLinks'

const november = { from: '2026-11-01' as IsoDate, to: '2026-11-30' as IsoDate }
const id = '7d3f0c8e-1b2a-4c5d-8e9f-0a1b2c3d4e5f' as Uuid

describe('document links', () => {
  const zone = process.env.TZ

  beforeEach(() => {
    process.env.TZ = 'Europe/Paris'
  })

  afterEach(() => {
    process.env.TZ = zone
  })

  it('asks for each document in the viewer zone', () => {
    expect(allAccountsStatementUrl(november)).toBe('/v1/statements/all.pdf?from=2026-11-01&to=2026-11-30&timezone=Europe%2FParis')
    expect(accountStatementUrl(id, november)).toBe(`/v1/accounts/${id}/statement.pdf?from=2026-11-01&to=2026-11-30&timezone=Europe%2FParis`)
    expect(receiptUrl(id)).toBe(`/v1/transactions/${id}/receipt.pdf?timezone=Europe%2FParis`)
    expect(tabDocumentUrl(id)).toBe(`/v1/tabs/${id}.pdf?timezone=Europe%2FParis`)
  })
})

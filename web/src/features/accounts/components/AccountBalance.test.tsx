import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { DecimalString } from '@/lib/contract/types'
import type { AccountView } from '../data/mappers'
import { AccountBalance } from './AccountBalance'

const account: AccountView = { id: 'a1', name: 'Main', ibanTail: '•• 1234', currency: 'EUR', balanceReported: true, balance: null, trace: [], gapNotice: null }

describe('account balance', () => {
  it('says there is no balance yet when the account has none', () => {
    render(<AccountBalance account={account} />)
    expect(screen.getByText('No balance yet')).toBeTruthy()
  })

  it('shows nothing for an account whose bank reports no real balance', () => {
    const { container } = render(<AccountBalance account={{ ...account, balanceReported: false }} />)
    expect(container.textContent).toBe('')
  })

  it('shows the amount when there is a balance', () => {
    render(<AccountBalance account={{ ...account, balance: '12.50' as DecimalString }} />)
    expect(screen.getByText(/12/, { selector: '.sr-only' })).toBeTruthy()
  })
})

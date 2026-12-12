import { describe, expect, it } from 'vitest'
import { navigation } from './useShellViewModel'

describe('main menu', () => {
  it('places Tabs between Recurring and Settings', () => {
    expect(navigation.map((item) => item.label)).toEqual(['Overview', 'Transactions', 'Accounts', 'Recurring', 'Tabs', 'Settings'])
    expect(navigation.find((item) => item.label === 'Tabs')?.to).toBe('/tabs')
  })
})

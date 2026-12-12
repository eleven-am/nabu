import { describe, expect, it } from 'vitest'
import { localPathOr, localPathParam, signInHref } from './redirect'

describe('sign-in return targets', () => {
  it('keeps a path inside nabu', () => {
    expect(localPathOr('/transactions?month=2026-11', '/')).toBe('/transactions?month=2026-11')
    expect(localPathParam.safeParse('/consent?request=x').success).toBe(true)
  })

  it('refuses a target that a browser would read as another host', () => {
    for (const target of ['//evil.example', '/\\evil.example', 'https://evil.example', 'evil']) {
      expect(localPathOr(target, '/')).toBe('/')
      expect(localPathParam.safeParse(target).success).toBe(false)
    }
  })

  it('carries the return target as one encoded value', () => {
    const href = new URL(signInHref('/bank-callback?state=a&code=b#c'), 'https://nabu.test')
    expect(href.pathname).toBe('/login')
    expect(href.searchParams.get('redirect')).toBe('/bank-callback?state=a&code=b#c')
  })
})

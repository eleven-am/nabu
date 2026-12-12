import { describe, expect, it } from 'vitest'
import { failureText } from './failureText'

describe('failureText', () => {
  it('names connectivity, rate limits, access and missing things the same way for every caller', () => {
    expect([{ kind: 'network' as const }, { kind: 'rateLimited' as const }, { kind: 'forbidden' as const }, { kind: 'notFound' as const }].map((failure) => failureText(failure, 'fallback'))).toEqual([
      'nabu could not be reached. Check your connection.',
      'Too many requests. Try again in a moment.',
      'You do not have access to this.',
      'This no longer exists.',
    ])
  })

  it('lets a caller name what a missing thing means in its own context', () => {
    expect(failureText({ kind: 'notFound' }, 'fallback', { notFound: 'This request has expired.' })).toBe('This request has expired.')
    expect(failureText({ kind: 'network' }, 'fallback', { notFound: 'This request has expired.' })).toBe('nabu could not be reached. Check your connection.')
  })

  it('says a refused credential ended the session, never that something went wrong', () => {
    expect(failureText({ kind: 'unauthorized' }, 'The key could not be revoked')).toBe('Your session ended. Sign in again.')
  })

  it('passes through the server reason for refused input', () => {
    expect(failureText({ kind: 'input', reason: 'taken', message: 'That name is taken' }, 'fallback')).toBe('That name is taken')
  })

  it('uses the caller wording for an unexplained failure, and our-side wording without one', () => {
    expect(failureText({ kind: 'unknown' }, 'The key could not be revoked')).toBe('The key could not be revoked')
    expect(failureText({ kind: 'unknown' })).toBe('Something went wrong on our side.')
  })
})

import { CODE_CONTRACT_MISMATCH, GolemCommitUnknownError, GolemContractMismatchError, GolemError, GolemHttpError, GolemUnauthenticatedError } from '@eleven-am/golem-client'
import { describe, expect, it } from 'vitest'
import { DataError, failureFromResponse, failureOf, isTransient, retryDelayOf } from './failures'

function graphqlError(code: string, message = 'refused', reason?: string) {
  return new GolemError({ message, extensions: reason === undefined ? { code } : { code, reason } })
}

describe('failureOf', () => {
  it('classifies golem GraphQL codes into the closed failure set', () => {
    expect(failureOf(graphqlError('UNAUTHENTICATED'))).toEqual({ kind: 'unauthorized' })
    expect(failureOf(graphqlError('FORBIDDEN'))).toEqual({ kind: 'forbidden' })
    expect(failureOf(graphqlError('NOT_FOUND'))).toEqual({ kind: 'notFound' })
  })

  it('keeps the reason and wording of a bad user input so views can show it', () => {
    expect(failureOf(graphqlError('BAD_USER_INPUT', 'Pick another name.', 'CATEGORY_NAME_TAKEN'))).toEqual({
      kind: 'input',
      reason: 'CATEGORY_NAME_TAKEN',
      message: 'Pick another name.',
    })
  })

  it('explains a merge refused for mixing currencies in words the person can act on', () => {
    const failure = failureOf(graphqlError('BAD_USER_INPUT', 'records in different currencies cannot be merged', 'MIXED_CURRENCIES'))
    expect(failure).toMatchObject({ kind: 'input', reason: 'MIXED_CURRENCIES' })
    expect(failure.kind === 'input' ? failure.message : '').toMatch(/different currencies.*payment out and a payment in/)
  })

  it('never exposes the text of an internal server error', () => {
    expect(failureOf(graphqlError('INTERNAL_SERVER_ERROR', 'sqlite: disk I/O error'))).toEqual({ kind: 'unknown' })
  })

  it('reports an expired socket session as unauthorized', () => {
    expect(failureOf(new GolemUnauthenticatedError('session ended'))).toEqual({ kind: 'unauthorized' })
  })

  it('reports a stale client contract so the app can ask for a reload', () => {
    expect(failureOf(new GolemContractMismatchError({ message: 'contract changed', extensions: { code: CODE_CONTRACT_MISMATCH } }))).toEqual({ kind: 'contractMismatch' })
  })

  it('maps HTTP statuses that carry no GraphQL error', () => {
    expect(failureOf(new GolemHttpError(401, 'unauthorized'))).toEqual({ kind: 'unauthorized' })
    expect(failureOf(new GolemHttpError(403, 'forbidden'))).toEqual({ kind: 'forbidden' })
    expect(failureOf(new GolemHttpError(502, 'bad gateway'))).toEqual({ kind: 'unknown' })
    expect(failureOf(graphqlError('GOLEM_SUBSCRIPTION_FORBIDDEN'))).toEqual({ kind: 'forbidden' })
  })

  it('classifies a mutation whose commit is unknown by its first error', () => {
    const first = graphqlError('BAD_USER_INPUT', 'Use at least 12 characters.', 'WEAK_PASSWORD')
    expect(failureOf(new GolemCommitUnknownError(first, [first], undefined))).toEqual({ kind: 'input', reason: 'WEAK_PASSWORD', message: 'Use at least 12 characters.' })
  })

  it('treats a rejected fetch as a network failure', () => {
    expect(failureOf(new TypeError('Failed to fetch'))).toEqual({ kind: 'network' })
  })

  it('passes a prepared data error through unchanged', () => {
    expect(failureOf(new DataError({ kind: 'forbidden' }))).toEqual({ kind: 'forbidden' })
  })

  it('treats anything else as unknown', () => {
    expect(failureOf(new Error('boom'))).toEqual({ kind: 'unknown' })
  })
})

describe('failureFromResponse', () => {
  it('turns a session refusal with a reason into an input failure, whatever the status', () => {
    const body = { code: 'BAD_USER_INPUT', reason: 'INVALID_CREDENTIALS', message: 'Username or password is incorrect.' }
    expect(failureFromResponse(401, body)).toEqual({ kind: 'input', reason: 'INVALID_CREDENTIALS', message: 'Username or password is incorrect.' })
  })

  it('falls back to the status when the body is not a refusal', () => {
    expect(failureFromResponse(403, { code: 'INTERNAL' })).toEqual({ kind: 'forbidden' })
    expect(failureFromResponse(500, null)).toEqual({ kind: 'unknown' })
  })
})

describe('isTransient', () => {
  it('retries only failures that may pass on their own', () => {
    expect(isTransient(new TypeError('Failed to fetch'))).toBe(true)
    expect(isTransient(graphqlError('INTERNAL_SERVER_ERROR'))).toBe(true)
  })

  it('never retries a refusal the user or the session has to resolve', () => {
    expect(isTransient(graphqlError('UNAUTHENTICATED'))).toBe(false)
    expect(isTransient(graphqlError('FORBIDDEN'))).toBe(false)
    expect(isTransient(graphqlError('NOT_FOUND'))).toBe(false)
    expect(isTransient(graphqlError('BAD_USER_INPUT', 'no', 'WEAK_PASSWORD'))).toBe(false)
  })

  it('never retries a server limit refusal, and hides its text', () => {
    const limit = graphqlError('QUERY_LIMIT_EXCEEDED', 'GraphQL query complexity 9090901 exceeds MaxComplexity (10000)')
    expect(failureOf(limit)).toEqual({ kind: 'unknown' })
    expect(isTransient(limit)).toBe(false)
  })

  it('never retries a stale client contract', () => {
    expect(isTransient(new GolemContractMismatchError({ message: 'contract changed', extensions: { code: CODE_CONTRACT_MISMATCH } }))).toBe(false)
  })
})

describe('retryDelayOf', () => {
  it('waits out the server rate limit window before retrying a 429', () => {
    expect(retryDelayOf(0, new GolemHttpError(429, 'too many requests'))).toBe(6_000)
  })

  it('waits as long as the server asks when a 429 names its retry time', () => {
    expect(retryDelayOf(0, new GolemHttpError(429, 'too many requests', 2_500))).toBe(2_500)
  })

  it('backs off further on each 429 that names no retry time, up to the longest wait', () => {
    expect(retryDelayOf(1, new GolemHttpError(429, 'too many requests'))).toBe(12_000)
    expect(retryDelayOf(2, new GolemHttpError(429, 'too many requests'))).toBe(24_000)
    expect(retryDelayOf(9, new GolemHttpError(429, 'too many requests'))).toBe(30_000)
  })

  it('backs off exponentially for other transient failures', () => {
    expect(retryDelayOf(0, new TypeError('offline'))).toBe(1_000)
    expect(retryDelayOf(1, new TypeError('offline'))).toBe(2_000)
  })

  it('classifies a 429 as rate limited', () => {
    expect(failureOf(new GolemHttpError(429, 'too many requests'))).toEqual({ kind: 'rateLimited' })
  })

  it('retries a rate-limited request because the window passes on its own', () => {
    expect(isTransient(new GolemHttpError(429, 'too many requests'))).toBe(true)
  })
})

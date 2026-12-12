import { classifyGolemError, GolemError, type GolemFailure } from '@eleven-am/golem-client'

export type DataFailure =
  | { kind: 'unauthorized' }
  | { kind: 'forbidden' }
  | { kind: 'notFound' }
  | { kind: 'rateLimited' }
  | { kind: 'input'; reason: string; message: string }
  | { kind: 'contractMismatch' }
  | { kind: 'network' }
  | { kind: 'unknown' }

export class DataError extends Error {
  readonly failure: DataFailure

  constructor(failure: DataFailure) {
    super(failure.kind)
    this.failure = failure
  }
}

function fromStatus(status: number): DataFailure {
  if (status === 401) return { kind: 'unauthorized' }
  if (status === 403) return { kind: 'forbidden' }
  if (status === 404) return { kind: 'notFound' }
  if (status === 429) return { kind: 'rateLimited' }
  return { kind: 'unknown' }
}

const inputWording: Readonly<Record<string, string>> = {
  MIXED_CURRENCIES: 'Those lines are in different currencies, so they cannot be merged. Only a payment out and a payment in can be paired as an exchange.',
}

function fromGolemFailure(failure: GolemFailure): DataFailure {
  switch (failure.kind) {
    case 'unauthenticated':
      return { kind: 'unauthorized' }
    case 'forbidden':
    case 'notFound':
    case 'rateLimited':
    case 'network':
      return { kind: failure.kind }
    case 'input':
      return { kind: 'input', reason: failure.reason ?? '', message: inputWording[failure.reason ?? ''] ?? failure.message }
    case 'contractMismatch':
    case 'protocolMismatch':
      return { kind: 'contractMismatch' }
    case 'limit':
    case 'server':
    case 'unknown':
      return { kind: 'unknown' }
  }
}

export function failureOf(error: unknown): DataFailure {
  if (error instanceof DataError) return error.failure
  if (error instanceof TypeError) return { kind: 'network' }
  return fromGolemFailure(classifyGolemError(error))
}

const TRANSIENT_RETRY_MS = 1_000
const RATE_LIMIT_RETRY_MS = 6_000
const LONGEST_RETRY_MS = 30_000
const TRANSIENT_KINDS: ReadonlySet<DataFailure['kind']> = new Set(['network', 'unknown', 'rateLimited'])

export function retryDelayOf(attempt: number, error: unknown) {
  const failure = classifyGolemError(error)
  if (failure.kind === 'rateLimited' && failure.retryAfterMs !== undefined) return failure.retryAfterMs
  const first = failure.kind === 'rateLimited' ? RATE_LIMIT_RETRY_MS : TRANSIENT_RETRY_MS
  return Math.min(first * 2 ** attempt, LONGEST_RETRY_MS)
}

export function isTransient(error: unknown) {
  if (error instanceof GolemError && !error.retryable) return false
  if (classifyGolemError(error).kind === 'limit') return false
  return TRANSIENT_KINDS.has(failureOf(error).kind)
}

export function failureFromResponse(status: number, body: unknown): DataFailure {
  if (typeof body === 'object' && body !== null && 'code' in body && body.code === 'BAD_USER_INPUT') {
    const reason = 'reason' in body && typeof body.reason === 'string' ? body.reason : ''
    const message = 'message' in body && typeof body.message === 'string' ? body.message : ''
    return { kind: 'input', reason, message }
  }
  return fromStatus(status)
}

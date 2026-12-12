import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { DataError } from '@/lib/golem/failures'
import { announcer, type Announcement } from './announcer'
import { announceFailure, announceOutcome } from './outcome'

let spoken: Announcement[] = []
let stop: () => void

beforeEach(() => {
  spoken = []
  stop = announcer.on('announced', (announcement) => spoken.push(announcement))
})

afterEach(() => stop())

describe('announceFailure', () => {
  it('says the server reason for refused input', () => {
    announceFailure(new DataError({ kind: 'input', reason: 'cooldown', message: 'Wait a minute' }), 'fallback')
    expect(spoken[0]).toMatchObject({ text: 'Wait a minute', tone: 'warn' })
  })

  it('distinguishes a network failure and a rate limit from the generic fallback', () => {
    announceFailure(new TypeError('offline'), 'fallback')
    announceFailure(new DataError({ kind: 'rateLimited' }), 'fallback')
    expect(spoken.map((entry) => entry.text)).toEqual(['nabu could not be reached. Check your connection.', 'Too many requests. Try again in a moment.'])
  })

  it('uses the caller wording for anything else', () => {
    announceFailure(new DataError({ kind: 'unknown' }), 'The sync could not start')
    expect(spoken[0]?.text).toBe('The sync could not start')
  })
})

describe('announceOutcome', () => {
  it('announces success as good news and reports it happened', async () => {
    const done = await announceOutcome(() => Promise.resolve(), { success: 'API key revoked', failure: 'The key could not be revoked' })
    expect(done).toBe(true)
    expect(spoken).toEqual([expect.objectContaining({ text: 'API key revoked', tone: 'good' })])
  })

  it('announces a failure as a warning with the shared wording', async () => {
    const done = await announceOutcome(() => Promise.reject(new TypeError('offline')), { success: 'API key revoked', failure: 'The key could not be revoked' })
    expect(done).toBe(false)
    expect(spoken).toEqual([expect.objectContaining({ text: 'nabu could not be reached. Check your connection.', tone: 'warn' })])
  })

  it('stays quiet on success when the outcome has nothing to say', async () => {
    await announceOutcome(() => Promise.resolve(), { success: null, failure: 'The connection could not start' })
    expect(spoken).toEqual([])
  })
})

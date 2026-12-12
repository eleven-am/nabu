import { failureOf } from '@/lib/data/operations'
import { session } from '@/lib/session/session'
import { announcer } from './announcer'
import { failureText } from './failureText'

export interface Outcome<T = unknown> {
  success: string | null | ((result: T) => string)
  failure: string
}

export function announceSuccess(text: string) {
  announcer.say(text, 'good')
}

export function announceFailure(error: unknown, fallback: string) {
  announcer.say(failureText(failureOf(error), fallback), 'warn')
}

function successText<T>(success: Outcome<T>['success'], result: T) {
  return typeof success === 'function' ? success(result) : success
}

export async function announceOutcome<T>(work: () => Promise<T>, outcome: Outcome<T>) {
  const generation = session.generation()
  try {
    const text = successText(outcome.success, await work())
    if (text !== null && session.isCurrent(generation)) announceSuccess(text)
    return true
  } catch (error) {
    if (session.isCurrent(generation)) announceFailure(error, outcome.failure)
    return false
  }
}

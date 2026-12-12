import type { DataFailure } from '@/lib/data/operations'

const ourSide = 'Something went wrong on our side.'

export const unreachableText = "Can't reach nabu right now — retrying."

export const sessionEndedText = 'Your session ended. Sign in again.'

export interface FailureContext {
  notFound?: string
}

export function failureText(failure: DataFailure, fallback = ourSide, context: FailureContext = {}) {
  switch (failure.kind) {
    case 'unauthorized':
      return sessionEndedText
    case 'input':
      return failure.message
    case 'network':
      return 'nabu could not be reached. Check your connection.'
    case 'rateLimited':
      return 'Too many requests. Try again in a moment.'
    case 'forbidden':
      return 'You do not have access to this.'
    case 'notFound':
      return context.notFound ?? 'This no longer exists.'
    default:
      return fallback
  }
}

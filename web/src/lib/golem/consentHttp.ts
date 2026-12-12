import { z } from 'zod'
import type { ConsentRequest, Scope } from '@/lib/contract/types'
import { DataError, failureFromResponse, type DataFailure } from './failures'
import { request } from './sessionHttp'

const requestView = z.object({
  client: z.object({ name: z.string(), kind: z.enum(['dynamic', 'metadata_document']) }),
  redirectHost: z.string(),
  requestedScope: z.enum(['read', 'read_write']),
  expiresAt: z.string(),
})

const decisionResult = z.object({ redirect: z.string() })

const refusalWording: Record<string, string> = {
  request_expired: 'This request has expired. Start again from the app.',
  scope_rejected: 'That access level is not allowed for this request.',
  signin_required: 'Sign in to continue.',
  invalid_decision: 'This answer could not be read. Start again from the app.',
}

function refusal(status: number, body: unknown): DataError {
  const reason = typeof body === 'object' && body !== null && 'reason' in body && typeof body.reason === 'string' ? body.reason : ''
  const message = refusalWording[reason]
  const failure: DataFailure = message === undefined ? failureFromResponse(status, body) : { kind: 'input', reason, message }
  return new DataError(failure)
}

export async function consentRequest(handle: string): Promise<ConsentRequest> {
  const { response, body } = await request('GET', `/oauth/consent/request?request=${encodeURIComponent(handle)}`)
  if (!response.ok) throw refusal(response.status, body)
  const parsed = requestView.safeParse(body)
  if (!parsed.success) throw new DataError({ kind: 'contractMismatch' })
  const view = parsed.data
  return {
    clientName: view.client.name,
    clientKind: view.client.kind,
    redirectHost: view.redirectHost,
    requestedScope: view.requestedScope,
    expiresAt: view.expiresAt as ConsentRequest['expiresAt'],
  }
}

export async function decideConsent(handle: string, approve: boolean, scope: Scope) {
  const { response, body } = await request('POST', '/oauth/consent', { request: handle, decision: approve ? 'approve' : 'deny', scope })
  if (!response.ok) throw refusal(response.status, body)
  const parsed = decisionResult.safeParse(body)
  if (!parsed.success) throw new DataError({ kind: 'contractMismatch' })
  return { redirectTo: parsed.data.redirect }
}

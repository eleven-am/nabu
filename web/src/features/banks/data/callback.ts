import { z } from 'zod'
import { DataError, failureFromResponse } from '@/lib/golem/failures'
import { request } from '@/lib/golem/sessionHttp'
import { linkSearch } from '@/lib/routing/search'

export const BANK_CALLBACK_PATH = '/bank-callback'

export const bankCallbackSearch = linkSearch({ state: z.string().min(1).max(512), code: z.string().min(1).max(4096) })

export interface BankCallback {
  state: string
  code: string
}

export function bankCallbackHref(callback: BankCallback) {
  return `${BANK_CALLBACK_PATH}?${new URLSearchParams({ state: callback.state, code: callback.code })}`
}

export async function completeBankConnection(callback: BankCallback) {
  const { response, body } = await request('POST', '/v1/auth/callback', { state: callback.state, code: callback.code })
  if (!response.ok) throw new DataError(failureFromResponse(response.status, body))
}

export async function abandonBankConnection(state: string) {
  const { response, body } = await request('POST', '/v1/auth/callback', { state })
  const failure = failureFromResponse(response.status, body)
  if (response.ok || (failure.kind === 'input' && failure.reason === 'CALLBACK_INCOMPLETE')) return
  throw new DataError(failure)
}

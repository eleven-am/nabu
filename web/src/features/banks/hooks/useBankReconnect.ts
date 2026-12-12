import { useCallback } from 'react'
import { useNabuMutation } from '@/lib/data/hooks'
import { announceOutcome } from '@/lib/announce/outcome'

export interface ReconnectableBank {
  name: string
  country: string
}

export function useBankReconnect() {
  const reconnect = useNabuMutation('startBankConnection')
  const reconnectTo = useCallback(
    (bank: ReconnectableBank) =>
      announceOutcome(
        async () => {
          const result = await reconnect.mutateAsync({ aspspName: bank.name, aspspCountry: bank.country })
          window.location.assign(result.authorizationUrl)
        },
        { success: null, failure: 'The reconnection could not start' },
      ),
    [reconnect],
  )
  return { reconnectTo, reconnecting: reconnect.isPending }
}

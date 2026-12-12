import { useCallback, useMemo } from 'react'
import type { Bank, BankCountry } from '@/lib/contract/types'
import type { ViewState } from '@/ui/StateView'
import { announceOutcome } from '@/lib/announce/outcome'
import { useNabuMutation, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { defaultCountry } from '../data/mappers'
import { useConnectActions, useConnectState } from '../state/connect'

export function useConnectViewModel() {
  const draft = useConnectState()
  const { setCountry, setQuery, close } = useConnectActions()
  const countries = useNabuQuery('bankCountries', undefined, draft.open)
  const country = useMemo(() => draft.country ?? (countries.data ? defaultCountry(countries.data) : null), [draft.country, countries.data])
  const banks = useNabuQuery('banks', { country: country ?? '', search: draft.query }, draft.open && country !== null)
  const start = useNabuMutation('startBankConnection')
  const bankList = useMemo<ViewState<{ banks: Bank[] }>>(
    () => (country === null ? { state: 'loading' } : viewOf(banks, (data) => ({ banks: data }))),
    [country, banks],
  )
  const picker = useMemo(() => viewOf<BankCountry[], { options: BankCountry[] }>(countries, (options) => (options.length === 0 ? null : { options })), [countries])

  const choose = useCallback(
    async (name: string) => {
      if (country === null) return
      await announceOutcome(
        async () => {
          const result = await start.mutateAsync({ aspspName: name, aspspCountry: country })
          close()
          window.location.assign(result.authorizationUrl)
        },
        { success: null, failure: 'The connection could not start' },
      )
    },
    [start, country, close],
  )

  return {
    open: draft.open,
    country: country ?? '',
    picker,
    query: draft.query,
    bankList,
    starting: start.isPending,
    setCountry,
    setQuery,
    close,
    choose,
  }
}

import { useCallback, useMemo, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useNabuMutation, useNabuPages, viewOf } from '@/lib/data/hooks'
import { failureOf } from '@/lib/data/operations'
import { failureText } from '@/lib/announce/failureText'
import { tabListItemOf } from '../data/mappers'

const couldNotCreate = 'The tab could not be created. Try again.'

export function useTabsViewModel() {
  const tabs = useNabuPages('tabs', undefined)
  const create = useNabuMutation('createTab')
  const navigate = useNavigate()
  const [draft, setDraft] = useState<string | null>(null)
  const [failure, setFailure] = useState<string | null>(null)

  const view = useMemo(() => viewOf(tabs.items, (rows) => (rows.length === 0 ? null : { tabs: rows.map(tabListItemOf) })), [tabs.items])

  const startNew = useCallback(() => {
    setDraft('')
    setFailure(null)
  }, [])

  const cancelNew = useCallback(() => {
    setDraft(null)
    setFailure(null)
  }, [])

  const submitNew = useCallback(async () => {
    if (draft === null) return
    try {
      const tab = await create.mutateAsync({ name: draft.trim(), note: null })
      setDraft(null)
      await navigate({ to: '/tabs/$tabId', params: { tabId: tab.id } })
    } catch (error) {
      setFailure(failureText(failureOf(error), couldNotCreate))
    }
  }, [draft, create, navigate])

  return {
    view,
    hasMore: tabs.hasMore,
    loadingMore: tabs.loadingMore,
    loadMore: tabs.loadMore,
    draft,
    failure,
    creating: create.isPending,
    startNew,
    editDraft: setDraft,
    cancelNew,
    submitNew,
  }
}

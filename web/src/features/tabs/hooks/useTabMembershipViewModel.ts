import { useCallback, useMemo, useState } from 'react'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { failureOf } from '@/lib/data/operations'
import { failureText } from '@/lib/announce/failureText'
import { announceOutcome } from '@/lib/announce/outcome'
import type { Uuid } from '@/lib/contract/types'
import type { ViewState } from '@/ui/StateView'

const couldNotCreate = 'The tab could not be created. Try again.'

export function useTabMembershipViewModel(eventId: Uuid) {
  const tabs = useNabuPages('tabs', undefined)
  const holding = useNabuQuery('eventTabs', { eventId })
  const add = useNabuMutation('addToTab')
  const remove = useNabuMutation('removeFromTab')
  const create = useNabuMutation('createTab')
  const [draft, setDraft] = useState<string | null>(null)
  const [failure, setFailure] = useState<string | null>(null)

  const options = useMemo((): ViewState<{ tabs: { id: Uuid; name: string; added: boolean }[] }> => {
    const held = viewOf(holding, (ids) => ({ members: new Set(ids) }))
    if (held.state !== 'ready') return held
    return viewOf(tabs.items, (rows) => (rows.length === 0 ? null : { tabs: rows.map((tab) => ({ id: tab.id, name: tab.name, added: held.members.has(tab.id) })) }))
  }, [tabs.items, holding])

  const toggle = useCallback(
    (tabId: Uuid, name: string, added: boolean) =>
      added
        ? announceOutcome(() => remove.mutateAsync({ tabId, eventIds: [eventId] }), { success: `Removed from ${name}`, failure: `This could not be removed from ${name}. Try again.` })
        : announceOutcome(() => add.mutateAsync({ tabId, eventIds: [eventId] }), { success: `Added to ${name}`, failure: `This could not be added to ${name}. Try again.` }),
    [add, remove, eventId],
  )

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
      await announceOutcome(() => add.mutateAsync({ tabId: tab.id, eventIds: [eventId] }), { success: `Added to ${tab.name}`, failure: `${tab.name} was created, but this could not be added to it. Try again.` })
    } catch (error) {
      setFailure(failureText(failureOf(error), couldNotCreate))
    }
  }, [draft, create, add, eventId])

  return {
    options,
    hasMore: tabs.hasMore,
    loadingMore: tabs.loadingMore,
    loadMore: tabs.loadMore,
    busy: add.isPending || remove.isPending || create.isPending,
    draft,
    failure,
    startNew,
    editDraft: setDraft,
    cancelNew,
    submitNew,
    toggle,
  }
}

import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Uuid } from '@/lib/contract/types'
import { ledgerEvent } from '../data/events.fixture'
import { toRow } from '../data/mappers'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { transactionSheet, useTransactionSheetState } from '../state/sheet'
import { useEventChooser } from './useEventChooser'

const data = vi.hoisted(() => ({ merge: vi.fn(), same: vi.fn() }))

vi.mock('@/lib/data/hooks', () => ({
  useNabuMutation: (name: string) => ({ mutateAsync: name === 'mergeRecords' ? data.merge : data.same, isPending: false }),
}))

const first = toRow(ledgerEvent({ id: 'e1' as Uuid, faceRecordID: 'r1' as Uuid, payeeKey: 'anthropicireland', payeeName: 'Anthropic Ireland' }))
const second = toRow(ledgerEvent({ id: 'e2' as Uuid, faceRecordID: 'r2' as Uuid, payeeKey: 'anthropic', payeeName: 'Anthropic' }))

function render() {
  return renderHook(() => ({ chooser: useEventChooser(), state: useTransactionSheetState() }))
}

describe('useEventChooser', () => {
  afterEach(() => {
    cleanup()
    transactionSheet.stopPicking()
    transactionSheet.follow(null)
  })

  beforeEach(() => {
    data.merge.mockReset().mockResolvedValue(true)
    data.same.mockReset().mockResolvedValue(true)
  })

  it('opens the sheet of a row through the address bar when nothing is being picked', async () => {
    const address = sheetAddressInMemory()
    const { result } = render()

    await act(() => result.current.chooser.choose(second))

    expect(address.search()).toEqual({ transactionSheet: 'e2' })
    expect(result.current.chooser.prompt).toBeNull()
  })

  it('merges the face lines of the two events picked', async () => {
    const { result } = render()
    act(() => {
      transactionSheet.startPicking('merge', first)
    })
    expect(result.current.chooser.prompt?.text).toBe('Pick the line that is the same thing as Anthropic Ireland.')

    await act(() => result.current.chooser.choose(second))

    expect(data.merge).toHaveBeenCalledWith({ recordId: 'r1', otherRecordId: 'r2' })
    expect(result.current.state.picking).toBeNull()
    expect(result.current.state.eventId).toBeNull()
  })

  it('makes the first payee the same as the payee picked', async () => {
    const { result } = render()
    act(() => {
      transactionSheet.startPicking('samePayee', first)
    })

    await act(() => result.current.chooser.choose(second))

    expect(data.same).toHaveBeenCalledWith({ payeeKey: 'anthropicireland', sameAs: 'anthropic' })
  })

  it('stops picking when the same row is picked again or the prompt is cancelled', async () => {
    const { result } = render()
    act(() => {
      transactionSheet.startPicking('merge', first)
    })

    await act(() => result.current.chooser.choose(first))
    expect(result.current.state.picking).toBeNull()

    act(() => {
      transactionSheet.startPicking('merge', first)
    })
    act(() => result.current.chooser.prompt?.cancel())
    expect(result.current.state.picking).toBeNull()
    expect(data.merge).not.toHaveBeenCalled()
  })

  it('keeps picking when the merge fails', async () => {
    data.merge.mockRejectedValue(new Error('network'))
    const { result } = render()
    act(() => {
      transactionSheet.startPicking('merge', first)
    })

    await act(() => result.current.chooser.choose(second))

    expect(result.current.state.picking?.from).toEqual(first)
  })
})

import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IsoDateTime } from '@/lib/contract/types'
import { SyncStatus } from './SyncStatus'

const model = vi.hoisted(() => ({ status: { state: 'loading' } as unknown, bankingMissing: false, syncNow: vi.fn() }))

vi.mock('../hooks/useSyncViewModel', () => ({ useSyncViewModel: () => ({ status: model.status, bankingMissing: model.bankingMissing, syncing: false, syncNow: model.syncNow }) }))

const later = '2026-12-06T00:00:00Z' as IsoDateTime

afterEach(cleanup)

beforeEach(() => {
  model.bankingMissing = false
  model.status = { state: 'loading' }
})

describe('sync status', () => {
  it.each([false, true])('says the same thing in the compact and the full line (compact: %s)', (compact) => {
    model.status = { state: 'ready', last: 'Last synced 3 hours ago', availability: { kind: 'waiting', sentence: 'Daily limit reached · next sync in', until: later } }
    render(<SyncStatus compact={compact} />)

    expect(screen.getByText('Last synced 3 hours ago')).toBeTruthy()
    expect(screen.getByText(/^Daily limit reached · next sync in/)).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('does not claim the banks never synced while the status loads', () => {
    render(<SyncStatus />)
    expect(screen.queryByText('Never synced')).toBeNull()
  })

  it('names the failure with the shared wording instead of a silently disabled button', () => {
    model.status = { state: 'error', failure: { kind: 'network' } }
    render(<SyncStatus />)

    expect(screen.getByText('nabu could not be reached. Check your connection.')).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('offers a sync when one is available', () => {
    model.status = { state: 'ready', last: 'Never synced', availability: { kind: 'available' } }
    render(<SyncStatus />)

    expect((screen.getByRole('button', { name: 'Sync now' }) as HTMLButtonElement).disabled).toBe(false)
  })

  it('keeps the compact line off the page until banking is set up', () => {
    model.bankingMissing = true
    model.status = { state: 'ready', last: 'Never synced', availability: { kind: 'unavailable', sentence: 'Banking is not set up' } }
    render(<SyncStatus compact />)

    expect(screen.queryByText('Never synced')).toBeNull()
  })
})

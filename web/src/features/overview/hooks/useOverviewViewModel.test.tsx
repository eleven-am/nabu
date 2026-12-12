import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { DataError } from '@/lib/golem/failures'
import { useOverviewViewModel } from './useOverviewViewModel'

const reads = vi.hoisted(() => ({ attention: {} as Record<string, unknown> }))

vi.mock('@tanstack/react-router', () => ({ getRouteApi: () => ({ useSearch: () => ({}) }) }))
vi.mock('@/lib/session/session', () => ({ useSessionState: () => false }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: () => ({ isPending: true, isError: false, error: null, data: undefined }),
  useNabuEveryPage: () => reads.attention,
}))

const unreachable = new DataError({ kind: 'network' })

describe('overview attention notice', () => {
  beforeEach(() => {
    reads.attention = { isPending: true, isError: false, error: null, data: undefined }
  })

  it('reports a failed attention read instead of looking like nothing needs attention', () => {
    reads.attention = { isPending: false, isError: true, error: unreachable, data: undefined }
    const { result } = renderHook(() => useOverviewViewModel())
    expect(result.current.notice).toEqual({ state: 'error', failure: { kind: 'network' } })
  })

  it('is empty once loaded with nothing to say', () => {
    reads.attention = { isPending: false, isError: false, error: null, data: [] }
    const { result } = renderHook(() => useOverviewViewModel())
    expect(result.current.notice).toEqual({ state: 'empty' })
  })

  it('is loading until the read answers', () => {
    const { result } = renderHook(() => useOverviewViewModel())
    expect(result.current.notice).toEqual({ state: 'loading' })
  })
})

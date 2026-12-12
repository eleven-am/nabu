import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RouterProvider } from '@tanstack/react-router'
import { getSnapshot } from '@eleven-am/notifier'
import { announcer } from '@/lib/announce/announcer'
import { appRouterAt } from '@/testing/appRouter'
import { PayeeSheet } from './PayeeSheet'

const website = vi.hoisted(() => ({ finish: null as ((value: unknown) => void) | null, hang: false }))

vi.mock('@/features/categories/hooks/useMerchantAssignment', () => ({ useMerchantAssignment: () => ({ assignMerchant: () => Promise.resolve(), busy: false }) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuPages: () => ({ items: { isPending: false, isError: false, error: null, data: [] }, hasMore: false, loadingMore: false, loadMore: () => undefined }),
  useNabuEveryPage: () => ({ isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }),
  useNabuQuery: () => ({ isPending: false, isError: false, error: null, data: undefined }),
  useNabuMutation: () => ({
    mutateAsync: () => (website.hang ? new Promise(() => undefined) : new Promise((resolve) => (website.finish = resolve))),
    isPending: false,
  }),
}))
vi.mock('../data/payee', () => ({
  payeeViewOf: ({ payeeKey }: { payeeKey: string }) => ({
    payeeKey,
    name: 'Lidl',
    logoUrl: null,
    website: null,
    category: { name: 'Groceries', color: 'olive' },
    categoryId: null,
    stats: null,
    series: [],
    months: [],
    aliases: [],
    ownAccount: false,
  }),
}))
vi.mock('@/ui/Sheet', () => ({
  Sheet: ({ open, title, onClose, children }: { open: boolean; title: string; onClose: () => void; children: unknown }) =>
    open ? (
      <section role="dialog" aria-label={title}>
        <button type="button" onClick={onClose}>
          Close
        </button>
        {children as never}
      </section>
    ) : null,
}))

function routerAt(entry: string) {
  return appRouterAt(entry, [{ path: '/', component: () => <p>Overview</p> }], PayeeSheet)
}

async function saveWebsite() {
  fireEvent.click(await screen.findByRole('button', { name: 'Set website' }))
  fireEvent.change(screen.getByRole('textbox', { name: 'Lidl website' }), { target: { value: 'lidl.fr' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(screen.getByRole('button', { name: 'Set website' }).hasAttribute('disabled')).toBe(true))
}

beforeEach(() => {
  website.hang = false
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

describe('the payee sheet while a save is running', () => {
  it('leaves the sheet alone when a save from before it was closed and reopened finishes', async () => {
    const router = routerAt('/?payeeSheet=lidl')
    render(<RouterProvider router={router as never} />)
    await saveWebsite()

    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await act(() => router.navigate({ to: '/', search: { payeeSheet: 'lidl' } } as never))
    await screen.findByRole('dialog', { name: 'Lidl' })
    await act(async () => {
      website.finish?.(true)
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(screen.getByRole('button', { name: 'Set website' }).hasAttribute('disabled')).toBe(false)
    expect(getSnapshot(announcer).current?.text).not.toBe('Looking up the logo for Lidl')
  })

  it('says it is still working once a save has hung for thirty seconds', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })
    website.hang = true
    const router = routerAt('/?payeeSheet=lidl')
    render(<RouterProvider router={router as never} />)
    await saveWebsite()
    expect(screen.queryByText('Still working…')).toBeNull()

    await act(() => vi.advanceTimersByTimeAsync(30_000))

    expect(screen.getByText('Still working…')).toBeTruthy()
  })
})

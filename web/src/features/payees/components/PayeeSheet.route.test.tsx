import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { z } from 'zod'
import { RouterProvider } from '@tanstack/react-router'
import { appRouterAt } from '@/testing/appRouter'
import { PayeeSheet } from './PayeeSheet'
import { PayeeLink } from './PayeeLink'

vi.mock('../hooks/usePayeeViewModel', () => ({ usePayeeViewModel: () => ({ view: { state: 'empty' } }) }))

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
  return appRouterAt(entry, [
    { path: '/', component: () => <p>Overview</p> },
    {
      path: 'transactions',
      validateSearch: z.object({ merchant: z.string().optional(), payee: z.string().optional() }),
      component: () => (
        <PayeeLink payeeKey="lidl" name="Lidl">
          Lidl
        </PayeeLink>
      ),
    },
  ], PayeeSheet)
}

afterEach(cleanup)

describe('the payee sheet in the address bar', () => {
  it('opens and closes on the page it was opened from, keeping that page’s filters', async () => {
    const router = routerAt('/transactions?merchant=lid')
    render(<RouterProvider router={router as never} />)

    fireEvent.click(await screen.findByRole('link', { name: 'Everything with Lidl' }))
    await screen.findByRole('dialog')
    expect(router.state.location.pathname).toBe('/transactions')
    expect(router.state.location.search).toEqual({ merchant: 'lid', payeeSheet: 'lidl' })

    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(router.state.location.pathname).toBe('/transactions')
    expect(router.state.location.search).toEqual({ merchant: 'lid' })
    expect(screen.queryByText('Overview')).toBeNull()
  })

  it('leaves the payee filter of the transactions page alone while it opens and closes', async () => {
    const router = routerAt('/transactions?payee=aldi')
    render(<RouterProvider router={router as never} />)

    fireEvent.click(await screen.findByRole('link', { name: 'Everything with Lidl' }))
    await screen.findByRole('dialog')
    expect(router.state.location.search).toEqual({ payee: 'aldi', payeeSheet: 'lidl' })

    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(router.state.location.search).toEqual({ payee: 'aldi' })
  })
})

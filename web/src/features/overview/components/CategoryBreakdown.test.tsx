import type { ReactNode } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { IsoDate } from '@/lib/contract/types'
import { CategoryBreakdown } from './CategoryBreakdown'

vi.mock('@tanstack/react-router', () => {
  const router = {
  Link: ({ to, children, ...rest }: { to: string; children: ReactNode; className?: string }) => (
    <a href={to} className={rest.className}>
      {children}
    </a>
  ),
}
  return { ...router, createLink: () => router.Link }
})

const span = { from: '2026-12-01' as IsoDate, to: '2026-12-31' as IsoDate }
const lines = [{ key: 'none', name: 'Uncategorised', color: 'ash', total: '10.000', weight: 1 }] as never

describe('CategoryBreakdown coverage', () => {
  afterEach(cleanup)

  it('links to the review list while some spending is uncategorised', () => {
    render(<CategoryBreakdown lines={lines} coverage={72} currency="EUR" span={span} />)

    expect(screen.getByRole('link', { name: /72% categorised/ }).getAttribute('href')).toBe('/review')
  })

  it('shows plain coverage with no link once everything is categorised', () => {
    render(<CategoryBreakdown lines={lines} coverage={100} currency="EUR" span={span} />)

    expect(screen.getByText('100% categorised')).toBeTruthy()
    expect(screen.queryByRole('link', { name: /% categorised/ })).toBeNull()
  })
})

import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { AnchorHTMLAttributes, ComponentType } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SettingsPage } from './SettingsPage'

const sections = vi.hoisted(() => ({ managesCredentials: true }))
const actions = vi.hoisted(() => ({ removeCategory: vi.fn(), editCategory: vi.fn(), revokeKey: vi.fn(), revokeGrant: vi.fn(), revokeInvite: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({
  createLink: (Anchor: ComponentType<AnchorHTMLAttributes<HTMLAnchorElement>>) => (props: { to: string; children?: string }) => <Anchor href={props.to}>{props.children}</Anchor>,
}))

vi.mock('../hooks/useSettingsSectionsViewModel', () => ({
  useSettingsSectionsViewModel: () => ({
    ...actions,
    now: Date.UTC(2026, 11, 9),
    isAdmin: true,
    managesCredentials: sections.managesCredentials,
    categories: { state: 'ready', rows: [{ id: 'c1', name: 'Pets', color: 'sand', label: { name: 'Pets', color: 'var(--color-cat-sand)' } }] },
    grants: { state: 'ready', rows: [{ id: 'g1', name: 'Claude', detail: 'Can read' }] },
    keys: { state: 'ready', rows: [{ id: 'k1', name: 'laptop', detail: 'nb_1… · read' }] },
    invites: { state: 'ready', rows: [{ id: 'i1', email: 'sam@example.com', detail: 'expires in 6 days' }] },
    email: { state: 'error', failure: { kind: 'network' } },
    mail: { state: 'loading' },
    banking: { state: 'ready', appId: null },
    logos: { state: 'ready', on: false },
    payeeNames: { state: 'ready', on: true, healthy: false, summary: 'DescriptorAPI rejected the key. Payees keep the names the bank sends until it is replaced.' },
    notifications: { state: 'ready', priceAlertEmails: true },
  }),
}))

describe('SettingsPage', () => {
  afterEach(cleanup)

  beforeEach(() => {
    sections.managesCredentials = true
    for (const action of Object.values(actions)) action.mockReset()
  })

  it('hides passwords, keys, invites and connected apps when the identity provider manages sign-in', () => {
    sections.managesCredentials = false

    render(<SettingsPage />)

    for (const title of ['Password', 'API keys', 'Invites', 'Connected apps']) expect(screen.queryByText(title)).toBeNull()
    expect(screen.getByText('Categories')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeTruthy()
  })

  it('links to the terms and privacy pages', () => {
    render(<SettingsPage />)
    expect(screen.getByRole('link', { name: 'Terms' }).getAttribute('href')).toBe('/terms')
    expect(screen.getByRole('link', { name: 'Privacy' }).getAttribute('href')).toBe('/privacy')
  })

  it('names the item each Edit and Remove button acts on', () => {
    render(<SettingsPage />)
    fireEvent.click(screen.getByRole('button', { name: 'Edit Pets' }))
    expect(actions.editCategory).toHaveBeenCalledWith('c1')
    expect(screen.getByRole('button', { name: 'Remove Pets' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Revoke laptop' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Disconnect Claude' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Revoke invite for sam@example.com' })).toBeTruthy()
  })

  it('asks before removing, and removes only once confirmed', () => {
    render(<SettingsPage />)
    fireEvent.click(screen.getByRole('button', { name: 'Remove Pets' }))
    expect(actions.removeCategory).not.toHaveBeenCalled()
    const question = screen.getByRole('group', { name: 'Remove Pets?' })
    fireEvent.click(question.querySelector('button') as HTMLButtonElement)
    expect(actions.removeCategory).toHaveBeenCalledWith('c1', 'Pets')
  })

  it('cancels a revocation and gives focus back to the revoke button', () => {
    render(<SettingsPage />)
    fireEvent.click(screen.getByRole('button', { name: 'Revoke laptop' }))
    const cancel = screen.getByRole('button', { name: 'Cancel' })
    expect(document.activeElement).toBe(cancel)
    fireEvent.click(cancel)
    expect(actions.revokeKey).not.toHaveBeenCalled()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Revoke laptop' }))
  })

  it('cancels a confirmation with Escape', () => {
    render(<SettingsPage />)
    fireEvent.click(screen.getByRole('button', { name: 'Revoke laptop' }))
    fireEvent.keyDown(screen.getByRole('button', { name: 'Cancel' }), { key: 'Escape' })
    expect(screen.queryByRole('group', { name: 'Revoke laptop?' })).toBeNull()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Revoke laptop' }))
    expect(actions.revokeKey).not.toHaveBeenCalled()
  })

  it('revokes a key once confirmed', () => {
    render(<SettingsPage />)
    fireEvent.click(screen.getByRole('button', { name: 'Revoke laptop' }))
    fireEvent.click(screen.getByRole('button', { name: 'Revoke laptop' }))
    expect(actions.revokeKey).toHaveBeenCalledWith('k1')
  })

  it('shows a failed read and a rejected payee-name key instead of plain states', () => {
    render(<SettingsPage />)
    expect(screen.getByText('nabu could not be reached. Check your connection.')).toBeTruthy()
    expect(screen.getByText('DescriptorAPI rejected the key. Payees keep the names the bank sends until it is replaced.')).toBeTruthy()
    expect(screen.queryByText(/^On ·/)).toBeNull()
  })
})

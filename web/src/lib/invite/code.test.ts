import { describe, expect, it } from 'vitest'
import type { InviteCodeFormat } from '@/lib/contract/types'
import { formatInviteCode, inviteCodeText } from './code'

const format: InviteCodeFormat = { alphabet: 'ABCDEFGHJKMNPQRSTUVWXYZ', length: 6, groupLength: 3 }

describe('invite code text', () => {
  it.each(['kqmxzr', 'KQM-XZR', ' kqm xzr ', 'KQM - XZR', 'kqm-xzr'])('reads %j as KQMXZR', (typed) => {
    expect(inviteCodeText(typed, format)).toBe('KQMXZR')
  })

  it('stops at the length the server gives', () => {
    expect(inviteCodeText('kqmxzrab', format)).toBe('KQMXZR')
  })

  it('rejects a digit and any letter outside the server alphabet without losing a slot', () => {
    expect(inviteCodeText('k7qm2xzr', format)).toBe('KQMXZR')
    expect(inviteCodeText('kqoilmxz', format)).toBe('KQMXZ')
  })

  it('shows the code in the groups the server gives as it is typed', () => {
    expect(formatInviteCode('kq', format)).toBe('KQ')
    expect(formatInviteCode('kqm', format)).toBe('KQM')
    expect(formatInviteCode('kqmx', format)).toBe('KQM-X')
    expect(formatInviteCode('kqmxzr', format)).toBe('KQM-XZR')
    expect(formatInviteCode('KQM-XZR', format)).toBe('KQM-XZR')
  })
})

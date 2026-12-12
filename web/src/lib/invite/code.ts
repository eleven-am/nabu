import type { InviteCodeFormat } from '@/lib/contract/types'

export function inviteCodeText(text: string, format: InviteCodeFormat) {
  const upper = text.toUpperCase()
  return [...upper]
    .filter((character) => format.alphabet.includes(character))
    .join('')
    .slice(0, format.length)
}

export function formatInviteCode(text: string, format: InviteCodeFormat) {
  const code = inviteCodeText(text, format)
  return code.length > format.groupLength ? `${code.slice(0, format.groupLength)}-${code.slice(format.groupLength)}` : code
}

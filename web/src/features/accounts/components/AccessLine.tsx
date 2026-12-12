import { Countdown } from '@/ui/Countdown'
import type { BankAccess } from '../data/mappers'

export function AccessLine({ access }: { access: BankAccess }) {
  if (access.ended) return <>access ended</>
  if (access.ending && access.validUntil) {
    return (
      <>
        access ends in <Countdown until={access.validUntil} doneLabel="now" />
      </>
    )
  }
  if (access.until) return <>access until {access.until}</>
  return <>access unknown</>
}

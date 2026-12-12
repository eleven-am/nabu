import { Link } from '@tanstack/react-router'
import { Button } from '@/ui/Button'
import { MerchantMark } from '@/ui/MerchantMark'
import { Popover } from '@/ui/Popover'
import { StateView } from '@/ui/StateView'
import { LoadMore } from '@/ui/LoadMore'
import { useAlertsViewModel } from '../hooks/useAlertsViewModel'

export function AlertsBell() {
  const alerts = useAlertsViewModel()
  return (
    <div className="relative">
      <button type="button" onClick={alerts.toggle} aria-expanded={alerts.open} aria-label={alerts.unread > 0 ? `Alerts, ${alerts.unread} unread` : 'Alerts'} className="relative p-1 text-ink-2 transition-colors hover:text-ink">
        <svg aria-hidden viewBox="0 0 24 24" className="size-[18px] fill-none stroke-current" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
          <path d="M6 9a6 6 0 0 1 12 0c0 5 2 6.5 2 6.5H4S6 14 6 9Z" />
          <path d="M10 19a2 2 0 0 0 4 0" />
        </svg>
        {alerts.unread > 0 ? (
          <span className="absolute -right-0.5 -top-0.5 flex min-w-[15px] items-center justify-center rounded-full bg-accent px-1 text-[10px] leading-[15px] text-paper">{alerts.unread}</span>
        ) : null}
      </button>
      <Popover label="Alerts" open={alerts.open} onClose={alerts.close} className="absolute right-0 top-full mt-2 max-h-[70vh] w-[340px] max-w-[calc(100vw-3rem)] overflow-y-auto rounded-lg bg-surface p-4">
        <StateView view={alerts.list} empty="Nothing to tell you about." compact>
          {({ items }) => (
            <ul className="flex flex-col gap-3">
              {items.map((item) => (
                <li key={item.id} className="flex items-start gap-3">
                  <MerchantMark logoUrl={item.logoUrl} color="var(--color-cat-amber)" />
                  <Link to={item.to} onClick={alerts.close} className="min-w-0 flex-1 text-[13px] text-ink-2 transition-colors hover:text-ink">
                    {item.text}
                  </Link>
                  <Button tone="text" onClick={() => void alerts.dismissAlert(item.id)} className="shrink-0">
                    Dismiss
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </StateView>
        <LoadMore hasMore={alerts.hasMore} loading={alerts.loadingMore} onLoad={alerts.loadMore} endLabel="" />
      </Popover>
    </div>
  )
}

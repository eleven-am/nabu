import { Link } from '@tanstack/react-router'
import { Money } from '@/ui/Money'
import { TextLink } from '@/ui/TextLink'
import { Skeleton, StateView } from '@/ui/StateView'
import { useOverviewViewModel } from '../hooks/useOverviewViewModel'
import { FlowSection } from './FlowSection'
import { UpcomingBillsSummary } from '@/features/recurring/components/UpcomingBillsSummary'
import { SyncStatus } from '@/features/sync/components/SyncStatus'

export function OverviewPage() {
  const view = useOverviewViewModel()
  return (
    <div className="min-h-[60vh]">
      <div className="mb-12 flex flex-wrap items-start justify-between gap-x-8 gap-y-3 md:mb-20">
        <div className="flex flex-col gap-3">
          <UpcomingBillsSummary />
          <StateView view={view.notice} empty={null} skeleton={<span />} compact>
            {(notice) => (
              <Link to={notice.first.to} className="rise inline-flex items-center gap-3 text-[13px] text-ink-2 transition-colors hover:text-ink">
                <span aria-hidden className="size-1.5 rounded-full bg-accent" />
                {notice.first.text}
                {notice.more > 0 ? <span className="text-ink-3">and {notice.more} more</span> : null}
              </Link>
            )}
          </StateView>
        </div>
        <div className="ml-auto">
          <SyncStatus compact />
        </div>
      </div>

      <StateView
        view={view.holdings}
        empty={
          view.firstStep === 'credentials' ? (
            <TextLink to="/settings">Begin by adding your Enable Banking app →</TextLink>
          ) : view.firstStep === 'askAdmin' ? (
            <p>Ask your admin to set up banking.</p>
          ) : (
            <TextLink to="/accounts">Connect your first bank →</TextLink>
          )
        }
        skeleton={<Skeleton tall lines={1} />}
      >
        {(ready) => (
          <>
            <section className="rise">
              <Money amount={ready.active.total} currency={ready.active.currency} size="hero" />
              {ready.others.length > 0 ? (
                <p className="mt-5 flex flex-wrap gap-x-8 gap-y-2 text-[15px]">
                  {ready.others.map((other) => (
                    <Money key={other.currency} amount={other.total} currency={other.currency} />
                  ))}
                </p>
              ) : null}
            </section>
            <FlowSection selection={ready} />
          </>
        )}
      </StateView>
    </div>
  )
}

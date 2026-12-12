import { Button } from '@/ui/Button'
import { Money } from '@/ui/Money'
import { Segmented } from '@/ui/Segmented'
import { TextLink } from '@/ui/TextLink'
import { FlowBars } from '@/ui/FlowBars'
import { LineArt } from '@/ui/LineArt'
import { Skeleton, StateView } from '@/ui/StateView'
import { UpdatingRegion } from '@/ui/UpdatingRegion'
import type { HoldingSelection } from '../data/mappers'
import { useFlowViewModel } from '../hooks/useFlowViewModel'
import { CategoryBreakdown } from './CategoryBreakdown'


export function FlowSection({ selection }: { selection: HoldingSelection }) {
  const view = useFlowViewModel(selection)
  return (
    <section className="rise mt-14 md:mt-20" style={{ animationDelay: '150ms' }}>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Segmented label="Time frame" options={view.frames} value={view.frame} onChange={view.setFrame} />
        <div className="flex flex-wrap items-center gap-3">
          <Segmented label="Chart" options={view.charts} value={view.chart} onChange={view.setChart} />
          {view.currencyOptions.length > 1 ? <Segmented label="Currency" options={view.currencyOptions} value={view.currency} onChange={view.setCurrency} /> : null}
        </div>
      </div>
      <StateView view={view.view} empty={null} skeleton={<div className="mt-8"><Skeleton tall lines={1} /></div>}>
        {(ready) => (
          <UpdatingRegion label="Period figures" updating={view.updating}>
            {view.chart === 'balance' ? (
              <StateView view={view.trend} empty={<p className="mt-8 text-[13px] text-ink-3">No balance history for this period.</p>} skeleton={<div className="mt-8"><Skeleton tall lines={1} /></div>}>
                {(line) => (
                  <>
                    <div key={`trend-${view.caption}-${view.currency}`} className="mt-8 h-28 md:h-36" aria-label="Balance over time">
                      <LineArt values={line.values} tips={line.tips} width={1000} height={140} tone="ink" className="h-full w-full" />
                    </div>
                    <div className="mt-8 flex flex-wrap items-end gap-x-14 gap-y-6">
                      <div>
                        <p className="text-[13px] text-ink-3">Balance</p>
                        <div className="mt-2 flex items-baseline gap-3 text-[22px]">
                          <Money amount={line.start} currency={view.currency} muted />
                          <span aria-hidden className="text-[15px] text-ink-3">→</span>
                          <Money amount={line.end} currency={view.currency} />
                        </div>
                      </div>
                      <PeriodControls view={view} />
                    </div>
                  </>
                )}
              </StateView>
            ) : (
              <>
                <div key={`${view.caption}-${ready.flow.currency}`} className="-mx-2 -mt-16 overflow-x-auto px-2 pt-24">
                  <div className="min-w-[480px]">
                    <FlowBars columns={ready.bars} onSelect={view.openBar} height={112} />
                  </div>
                </div>
                <div className="mt-8 flex flex-wrap items-end gap-x-14 gap-y-6">
                  <div>
                    <p className="flex items-center gap-2 text-[13px] text-ink-3">
                      <span aria-hidden className="h-px w-4 bg-inflow" />
                      Received
                    </p>
                    <div className="mt-2 text-[22px]">
                      <Money amount={ready.flow.received} currency={ready.flow.currency} />
                    </div>
                  </div>
                  <div>
                    <p className="flex items-center gap-2 text-[13px] text-ink-3">
                      <span aria-hidden className="h-px w-4 bg-ink/55" />
                      Spent
                    </p>
                    <div className="mt-2 text-[22px]">
                      <Money amount={ready.flow.spent} currency={ready.flow.currency} />
                    </div>
                  </div>
                  <PeriodControls view={view} />
                </div>
              </>
            )}
            <CategoryBreakdown lines={ready.categories} coverage={ready.coverage} currency={ready.flow.currency} span={view.span} />
          </UpdatingRegion>
        )}
      </StateView>
    </section>
  )
}

function PeriodControls({ view }: { view: ReturnType<typeof useFlowViewModel> }) {
  return (
    <div className="ml-auto flex flex-col items-end gap-2">
      <div className="flex items-center gap-2 text-[12px] text-ink-3">
        {view.frame === 'all' ? null : (
          <Button tone="text" aria-label={view.frame === 'month' ? 'Previous month' : 'Previous year'} disabled={!view.canGoBack} onClick={view.previous} className="px-1">
            ‹
          </Button>
        )}
        <span>{view.caption}</span>
        {view.frame === 'all' ? null : (
          <Button tone="text" aria-label={view.frame === 'month' ? 'Next month' : 'Next year'} disabled={!view.canGoForward} onClick={view.next} className="px-1">
            ›
          </Button>
        )}
      </div>
      <TextLink to="/transactions" search={{ from: view.span.from, to: view.span.to }}>
        See transactions
      </TextLink>
    </div>
  )
}

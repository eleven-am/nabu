import { Button } from '@/ui/Button'
import { Field, TextInput } from '@/ui/Field'
import { LoadMore } from '@/ui/LoadMore'
import { Money } from '@/ui/Money'
import { Sheet } from '@/ui/Sheet'
import { Skeleton, StateView } from '@/ui/StateView'
import { useAddToTabViewModel } from '../hooks/useAddToTabViewModel'

export function AddToTabSheet() {
  const view = useAddToTabViewModel()
  return (
    <Sheet title={view.title} open={view.open} onClose={view.close} heading>
      <div className="grid grid-cols-2 gap-6">
        <Field label="From">
          <TextInput type="date" value={view.period.from} max={view.period.to} onChange={(event) => view.setFrom(event.target.value)} />
        </Field>
        <Field label="To">
          <TextInput type="date" value={view.period.to} min={view.period.from} onChange={(event) => view.setTo(event.target.value)} />
        </Field>
      </div>

      <div className="mt-8">
        <StateView view={view.rows} empty="Every transaction of these days is already in the tab." skeleton={<Skeleton lines={6} />} compact>
          {({ rows }) => (
            <ul className="divide-y divide-line border-y border-line">
              {rows.map((row) => (
                <li key={row.id}>
                  <label className="flex cursor-pointer items-center gap-3 py-3">
                    <input type="checkbox" checked={row.picked} onChange={() => view.toggle(row.id)} className="accent-accent" />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[14px] text-ink">{row.name}</span>
                      <span className="block text-[12px] text-ink-3">{row.detail}</span>
                    </span>
                    <Money amount={row.amount} currency={row.currency} direction={row.direction} />
                  </label>
                </li>
              ))}
            </ul>
          )}
        </StateView>
        <LoadMore hasMore={view.hasMore} loading={view.loadingMore} onLoad={view.loadMore} endLabel="" />
      </div>

      <div className="mt-6 flex items-center justify-between gap-4">
        <span className="text-[13px] text-ink-3">{view.selection}</span>
        <Button tone="primary" busy={view.busy} disabled={view.pickedCount === 0} onClick={() => void view.confirm()}>
          Add {view.pickedCount} to tab
        </Button>
      </div>
    </Sheet>
  )
}

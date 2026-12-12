import { StateView } from '@/ui/StateView'
import { useUpcomingBillsViewModel } from '../hooks/useUpcomingBillsViewModel'

export function UpcomingBillsSummary() {
  const upcoming = useUpcomingBillsViewModel()
  return (
    <StateView view={upcoming} empty={null} compact>
      {({ due, shortfalls, notices }) => (
        <div className="flex flex-col gap-1 text-[13px]">
          {due.map((line) => (
            <p key={line.key} className="text-ink-2">
              {line.text}
            </p>
          ))}
          {shortfalls.map((line) => (
            <p key={line.key} className="text-cat-amber">
              {line.text}
            </p>
          ))}
          {notices.map((line) => (
            <p key={line.key} className="text-ink-3">
              {line.text}
            </p>
          ))}
        </div>
      )}
    </StateView>
  )
}

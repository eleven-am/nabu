import { Sheet } from '@/ui/Sheet'
import { Select, TextInput } from '@/ui/Field'
import { BankMark } from '@/ui/BankMark'
import { Skeleton, StateView } from '@/ui/StateView'
import { useConnectViewModel } from '../hooks/useConnectViewModel'

export function ConnectSheet() {
  const view = useConnectViewModel()
  return (
    <Sheet title="Connect a bank" open={view.open} onClose={view.close} heading>
      <StateView view={view.picker} empty="No countries are available." skeleton={<Skeleton lines={1} />}>
        {({ options }) => (
          <>
            <Select aria-label="Country" value={view.country} onChange={(event) => view.setCountry(event.target.value)}>
              {options.map((country) => (
                <option key={country.code} value={country.code}>
                  {country.name}
                </option>
              ))}
            </Select>
            <TextInput value={view.query} onChange={(event) => view.setQuery(event.target.value)} placeholder="Search banks" aria-label="Search banks" className="mt-4 w-full" />
            <div className="mt-6 min-h-24">
              <StateView view={view.bankList} empty={null} compact skeleton={<p className="py-3 text-[13px] text-ink-3">Loading banks…</p>}>
                {({ banks }) => (
                  <ul aria-label="Banks">
                    {banks.length === 0 ? <li className="py-3 text-[13px] text-ink-3">{view.query ? 'No bank matches that name.' : 'No banks available here.'}</li> : null}
                    {banks.map((bank) => (
                      <li key={bank.name}>
                        <button type="button" disabled={view.starting} onClick={() => view.choose(bank.name)} className="-mx-3 flex w-[calc(100%+1.5rem)] items-center justify-between rounded-xl px-3 py-3 text-left text-[14px] text-ink transition-colors hover:bg-ink/[0.03] disabled:opacity-40">
                          <span className="flex items-center gap-3">
                            <BankMark name={bank.name} country={bank.country} />
                            {bank.name}
                          </span>
                          <span aria-hidden className="text-ink-3">→</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </StateView>
            </div>
          </>
        )}
      </StateView>
      <p className="mt-6 text-[12px] leading-relaxed text-ink-3">You will sign in at your bank. nabu only ever reads.</p>
    </Sheet>
  )
}

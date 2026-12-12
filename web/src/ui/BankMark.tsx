import { Monogram } from './Monogram'

export function bankLogoUrl(country: string, name: string) {
  return `/v1/bank-logo/${encodeURIComponent(country)}/${encodeURIComponent(name)}`
}

export function BankMark({ name, country }: { name: string; country: string }) {
  return (
    <span className="relative inline-flex size-8 shrink-0">
      <Monogram name={name} color="var(--ink-2)" />
      {country ? (
        <img
          src={bankLogoUrl(country, name)}
          alt=""
          loading="lazy"
          className="absolute inset-0 size-8 rounded-full bg-surface object-contain p-1"
          onError={(event) => {
            event.currentTarget.style.display = 'none'
          }}
        />
      ) : null}
    </span>
  )
}

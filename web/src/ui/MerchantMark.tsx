import { cx } from './cx'

export function MerchantMark({ logoUrl, color, size = 'row' }: { logoUrl: string | null; color: string; size?: 'row' | 'large' }) {
  const box = size === 'large' ? 'size-11' : 'size-7'
  return (
    <span className={cx('group relative inline-flex shrink-0 items-center justify-center', box)}>
      <span aria-hidden className={cx('size-1.5 rounded-full', logoUrl && 'hidden group-data-[failed=true]:block')} style={{ background: color }} />
      {logoUrl ? (
        <img
          src={logoUrl}
          alt=""
          loading="lazy"
          className={cx('absolute inset-0 rounded-full bg-ink/[0.06] object-contain group-data-[failed=true]:hidden', box, size === 'large' ? 'p-2.5' : 'p-1.5')}
          onError={(event) => {
            const holder = event.currentTarget.parentElement
            if (holder) holder.dataset.failed = 'true'
          }}
        />
      ) : null}
    </span>
  )
}

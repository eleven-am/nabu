import type { ReactNode } from 'react'
import { cx } from './cx'
import { useDocumentDownload } from './hooks/useDocumentDownload'

export function DownloadLink({ href, children, className }: { href: string; children: ReactNode; className?: string }) {
  const { download } = useDocumentDownload(href)
  return (
    <a href={href} download onClick={download} className={cx('text-[13px] text-ink-3 transition-colors hover:text-ink', className)}>
      {children}
    </a>
  )
}

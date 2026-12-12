import { useCallback, type MouseEvent } from 'react'
import { announceOutcome } from '@/lib/announce/outcome'
import { saveDocument } from '@/lib/download/saveDocument'

export function useDocumentDownload(href: string) {
  const download = useCallback(
    (event: MouseEvent<HTMLAnchorElement>) => {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
      event.preventDefault()
      void announceOutcome(() => saveDocument(href), { success: null, failure: 'The document could not be downloaded.' })
    },
    [href],
  )
  return { download }
}

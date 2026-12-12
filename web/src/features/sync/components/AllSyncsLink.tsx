import { TextLink } from '@/ui/TextLink'
import { openedSearch } from '@/ui/sheetRoute'
import { useCurrentPage } from '@/features/payees/hooks/useCurrentPage'

export function AllSyncsLink() {
  const page = useCurrentPage()
  return (
    <TextLink from={page} to="." search={(previous) => openedSearch(previous, 'syncs', true)} resetScroll={false} className="mt-2 inline-block">
      All syncs
    </TextLink>
  )
}

import { createFileRoute } from '@tanstack/react-router'
import { TabsPage } from '@/features/tabs/components/TabsPage'

export const Route = createFileRoute('/_app/tabs/')({
  component: TabsPage,
})

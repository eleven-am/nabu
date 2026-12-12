import { createFileRoute } from '@tanstack/react-router'
import { TabPage } from '@/features/tabs/components/TabPage'

export const Route = createFileRoute('/_app/tabs/$tabId')({
  component: TabPage,
})

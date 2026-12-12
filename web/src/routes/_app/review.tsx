import { createFileRoute } from '@tanstack/react-router'
import { ReviewPage } from '@/features/review/components/ReviewPage'

export const Route = createFileRoute('/_app/review')({
  component: ReviewPage,
})

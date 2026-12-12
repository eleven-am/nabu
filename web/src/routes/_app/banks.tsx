import { createFileRoute, redirect } from '@tanstack/react-router'

export const Route = createFileRoute('/_app/banks')({
  beforeLoad: () => {
    throw redirect({ to: '/accounts', replace: true })
  },
})

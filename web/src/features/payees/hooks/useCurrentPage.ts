import { useRouterState } from '@tanstack/react-router'

export function useCurrentPage() {
  return useRouterState({ select: (state) => state.matches[state.matches.length - 1]?.fullPath ?? '/' })
}

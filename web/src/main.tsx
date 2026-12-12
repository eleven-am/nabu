import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { RouterProvider } from '@tanstack/react-router'
import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { router } from './router'
import { golem, queryClient } from '@/lib/golem/client'
import { installShortcuts } from '@/lib/shortcuts/shortcuts'
import './styles.css'

installShortcuts(document)

const root = document.getElementById('root')
if (root) {
  createRoot(root).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <GolemProvider client={golem}>
          <RouterProvider router={router} />
        </GolemProvider>
      </QueryClientProvider>
    </StrictMode>,
  )
}

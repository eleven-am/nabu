import type { ZodType } from 'zod'
import { Outlet, createMemoryHistory, createRootRoute, createRoute, createRouter, type AnyRouter, type RouteComponent } from '@tanstack/react-router'
import { Route as AppRoute } from '@/routes/_app'
import { sheetRoute } from '@/ui/sheetRoute'

export interface TestPage {
  path: string
  component: RouteComponent
  validateSearch?: ZodType
}

export function appRouterAt(entry: string, pages: TestPage[], Sheets: RouteComponent) {
  const root = createRootRoute()
  const app = createRoute({
    getParentRoute: () => root,
    id: '_app',
    validateSearch: AppRoute.options.validateSearch,
    onEnter: AppRoute.options.onEnter as never,
    onStay: AppRoute.options.onStay as never,
    component: () => (
      <>
        <Outlet />
        <Sheets />
      </>
    ),
  })
  const children = pages.map((page) => createRoute({ getParentRoute: () => app, path: page.path, validateSearch: page.validateSearch as never, component: page.component }))
  const routeTree = root.addChildren([app.addChildren(children as never)] as never)
  const router: AnyRouter = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [entry] }) } as never)
  sheetRoute.attach(router)
  return router
}

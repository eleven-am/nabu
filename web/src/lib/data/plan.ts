import type { ResultOf, VariablesOf } from 'gql.tada'
import type { DocumentNode } from 'graphql'

export type Variables = Readonly<Record<string, unknown>>
export type GolemDocument = DocumentNode

export interface QueryPlan<R> {
  document: GolemDocument
  variables: Variables
  map: (raw: unknown) => R
}

export function plan<D extends GolemDocument, R>(document: D, variables: VariablesOf<D>, map: (data: ResultOf<D>) => R): QueryPlan<R> {
  return { document, variables: variables as Variables, map: (raw) => map(raw as ResultOf<D>) }
}

export interface GolemQuerySpec<V, R> {
  transport: 'live' | 'static'
  plan: (variables: V) => QueryPlan<R>
  expiresAt?: (result: R, fetchedAt: number) => number | null
  standsInWhileUnchanged?: readonly (keyof V)[]
  audience?: 'anyone'
}

export type PageTransport = 'continuation' | 'infinite'

export interface PagedQuerySpec<V, T, S = V> {
  transport: PageTransport
  plan: (variables: V) => QueryPlan<T[]>
  standInScopeOf: (variables: V) => S
  expiresAt?: (items: T[], fetchedAt: number) => number | null
}

export function pagedSpec<V, T>(transport: PageTransport, planOf: (variables: V) => QueryPlan<T[]>, expiresAt?: PagedQuerySpec<V, T>['expiresAt']): PagedQuerySpec<V, T> {
  return { transport, plan: planOf, standInScopeOf: (variables) => variables, expiresAt }
}

export interface MutationSpec<V, R> {
  document: GolemDocument
  variables: (variables: V) => Variables
  map: (data: unknown) => R
}

export async function sendMutation<V, R>(spec: MutationSpec<V, R>, send: (variables: Variables) => Promise<unknown>, variables: V): Promise<R> {
  return spec.map(await send(spec.variables(variables)))
}

export function graphqlMutation<D extends GolemDocument, V, R>(
  document: D,
  spec: { variables: (variables: V) => VariablesOf<D>; map: (data: ResultOf<D>) => R },
): MutationSpec<V, R> {
  return {
    document,
    variables: (variables) => spec.variables(variables) as Variables,
    map: (data) => spec.map(data as ResultOf<D>),
  }
}

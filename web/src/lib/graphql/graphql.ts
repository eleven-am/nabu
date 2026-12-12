import { initGraphQLTada } from 'gql.tada'
import type { introspection } from './graphql-env'
import type { DecimalString, IsoDate, IsoDateTime, Uuid } from './scalars'

export const graphql = initGraphQLTada<{
  introspection: introspection
  scalars: { Decimal: DecimalString; Date: IsoDate; DateTime: IsoDateTime; UUID: Uuid; BigInt: string }
}>()

export type { ResultOf, VariablesOf } from 'gql.tada'

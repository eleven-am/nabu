import { prepareDocumentChecks, type DocumentCheckBatch, type DocumentCheckInput } from '@eleven-am/golem-client'
import { golemClientManifest } from '@contract/zz_golem_client.gen'
import { pagedQuerySpecs, querySpecs } from './catalog'
import type { PagedItem, PagedQueryName, PagedVariables, PlainQueryName, Queries, StandInScope } from './operations'
import type { PagedQuerySpec, PageTransport } from './plan'
import { pageSamples, querySamples } from './samples'

const LATER_CONTINUATION = ['document-check-cursor']
const LATER_CURSOR = [{ ID: '00000000-0000-4000-8000-000000000001' }]

function queryChecks<N extends PlainQueryName>(name: N): DocumentCheckInput[] {
  const spec = querySpecs[name]
  return querySamples[name].map((variables: Queries[N]['variables'], index) => {
    const planned = spec.plan(variables)
    return { name: `${name} ${index}`, mode: spec.transport, document: planned.document, variables: planned.variables }
  })
}

function laterPageOf(transport: PageTransport) {
  return transport === 'continuation' ? { mode: 'continuation' as const, pageParams: LATER_CONTINUATION } : { mode: 'infinite' as const, pageParams: LATER_CURSOR }
}

function pageChecks<N extends PagedQueryName>(name: N): DocumentCheckInput[] {
  const spec: PagedQuerySpec<PagedVariables<N>, PagedItem<N>, StandInScope<N>> = pagedQuerySpecs[name]
  return pageSamples[name].map((variables: PagedVariables<N>, index) => {
    const planned = spec.plan(variables)
    return { name: `${name} ${index}`, ...laterPageOf(spec.transport), document: planned.document, variables: planned.variables }
  })
}

export function documentCheckBatch(): DocumentCheckBatch {
  const queries = (Object.keys(querySpecs) as PlainQueryName[]).flatMap(queryChecks)
  const pages = (Object.keys(pagedQuerySpecs) as PagedQueryName[]).flatMap(pageChecks)
  return prepareDocumentChecks(golemClientManifest, queries.concat(pages))
}

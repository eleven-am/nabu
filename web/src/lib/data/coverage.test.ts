import type { DocumentNode } from 'graphql'
import { describe, expect, it } from 'vitest'
import * as documents from './documents'
import { mutationSpecs, pagedQuerySpecs, querySpecs } from './catalog'
import { pageSamples, querySamples } from './samples'
import type { PagedQueryName, PlainQueryName } from './operations'

function documentsOfTheCatalog() {
  const found = new Set<DocumentNode>()
  for (const name of Object.keys(querySamples) as PlainQueryName[]) {
    const spec = querySpecs[name]
    for (const variables of querySamples[name]) found.add((spec.plan as (variables: unknown) => { document: DocumentNode })(variables).document)
  }
  for (const name of Object.keys(pageSamples) as PagedQueryName[]) {
    const spec = pagedQuerySpecs[name]
    for (const variables of pageSamples[name]) found.add((spec.plan as (variables: unknown) => { document: DocumentNode })(variables).document)
  }
  for (const spec of Object.values(mutationSpecs)) found.add(spec.document)
  return found
}

describe('document coverage', () => {
  const reachable = documentsOfTheCatalog()
  const operations = Object.entries(documents).filter(([, document]) => (document as DocumentNode).definitions.some((definition) => definition.kind === 'OperationDefinition'))

  it.each(operations)('%s is reachable from the catalog, so the live contract sweep exercises it', (_name, document) => {
    expect(reachable.has(document as DocumentNode)).toBe(true)
  })

  it('has a sample for every query the catalog declares', () => {
    expect(Object.keys(querySamples).sort()).toEqual(Object.keys(querySpecs).sort())
    expect(Object.keys(pageSamples).sort()).toEqual(Object.keys(pagedQuerySpecs).sort())
  })
})

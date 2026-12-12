import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { buildSchema, validate, type DocumentNode } from 'graphql'
import { describe, expect, it } from 'vitest'
import * as documents from './documents'

const schema = buildSchema(readFileSync(resolve(process.cwd(), '../internal/store/zz_golem_graphql.schema.graphqls'), 'utf8'))

const operations = Object.entries(documents).filter(([, document]) => (document as DocumentNode).definitions.some((definition) => definition.kind === 'OperationDefinition'))

describe('documents', () => {
  it('declares every query and mutation the data layer sends', () => {
    expect(operations.length).toBeGreaterThanOrEqual(40)
  })

  it.each(operations)('%s validates against the generated GraphQL schema', (_name, document) => {
    expect(validate(schema, document as DocumentNode)).toEqual([])
  })
})

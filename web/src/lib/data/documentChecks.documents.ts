import { writeFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { documentCheckBatch } from './documentChecks'

it('writes the requests golem check-documents measures against the server limits', () => {
  const target = process.env['NABU_DOCUMENT_CHECKS']
  expect(target, 'NABU_DOCUMENT_CHECKS must be provided by the Go harness').toBeTruthy()
  writeFileSync(String(target), JSON.stringify(documentCheckBatch()))
})

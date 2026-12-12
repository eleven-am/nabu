import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { StateView } from './StateView'

afterEach(cleanup)

describe('StateView', () => {
  it('keeps showing the loaded content with a small notice when a refresh failed', () => {
    render(
      <StateView view={{ state: 'ready', rows: ['Lidl'], refreshFailure: { kind: 'network' } }} empty="Nothing">
        {(ready) => <p>{ready.rows.join(',')}</p>}
      </StateView>,
    )
    expect(screen.getByText('Lidl')).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('Could not load everything. nabu could not be reached. Check your connection.')
  })
})

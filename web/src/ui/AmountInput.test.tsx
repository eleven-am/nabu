import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AmountInput } from './AmountInput'

afterEach(cleanup)

function field() {
  return screen.getByLabelText<HTMLInputElement>('Minimum amount')
}

describe('AmountInput', () => {
  it('refuses letters and a second decimal separator', () => {
    const commit = vi.fn()
    render(<AmountInput label="Minimum amount" placeholder="Min" value={undefined} onCommit={commit} />)

    fireEvent.change(field(), { target: { value: '1a' } })
    fireEvent.change(field(), { target: { value: '1.2.3' } })

    expect(field().value).toBe('')
    expect(commit).not.toHaveBeenCalled()
  })

  it('commits an empty amount when the field is cleared', () => {
    const commit = vi.fn()
    render(<AmountInput label="Minimum amount" placeholder="Min" value="12" onCommit={commit} />)

    fireEvent.change(field(), { target: { value: '' } })

    expect(commit).toHaveBeenLastCalledWith('')
  })

  it('shows a value changed from outside, such as a removed filter', () => {
    const { rerender } = render(<AmountInput label="Minimum amount" placeholder="Min" value="12" onCommit={vi.fn()} />)
    fireEvent.change(field(), { target: { value: '12.' } })

    rerender(<AmountInput label="Minimum amount" placeholder="Min" value={undefined} onCommit={vi.fn()} />)

    expect(field().value).toBe('')
  })

  it('filters on the whole amount while the decimals are being retyped', () => {
    const commit = vi.fn()
    render(<AmountInput label="Minimum amount" placeholder="Min" value="12.5" onCommit={commit} />)

    fireEvent.change(field(), { target: { value: '12.' } })

    expect(field().value).toBe('12.')
    expect(commit).toHaveBeenLastCalledWith('12')
  })
})

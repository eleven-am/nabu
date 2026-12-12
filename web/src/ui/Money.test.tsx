import { cleanup, render } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { DecimalString } from '@/lib/contract/types'
import { Money } from './Money'

afterEach(cleanup)

function spokenText(node: Node): string {
  if (node instanceof Element && node.getAttribute('aria-hidden') === 'true') return ''
  if (node.nodeType === Node.TEXT_NODE) return node.textContent ?? ''
  return Array.from(node.childNodes, spokenText).join('')
}

describe('Money', () => {
  it('reads out money leaving as negative when the direction says so', () => {
    const { container } = render(<Money amount={'12.50' as DecimalString} currency="EUR" direction="debit" />)
    expect(spokenText(container)).toBe('−€12.50')
  })

  it('reads out money arriving as positive when the direction says so', () => {
    const { container } = render(<Money amount={'12.50' as DecimalString} currency="EUR" direction="credit" size="large" />)
    expect(spokenText(container)).toBe('+€12.50')
  })

  it('reads out the sign of the amount itself without a direction', () => {
    const { container } = render(<Money amount={'-3.10' as DecimalString} currency="EUR" />)
    expect(spokenText(container)).toBe('−€3.10')
  })

  it('says an unknown amount is unavailable instead of reading out the dash', () => {
    const { container } = render(<Money amount={null} currency="EUR" />)
    expect(spokenText(container)).toBe('Amount unavailable')
  })
})

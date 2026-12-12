import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { CategoryTag } from './CategoryTag'

afterEach(cleanup)

describe('CategoryTag', () => {
  it('sits on the text baseline of the line it is in, with its dot centred on the name', () => {
    render(<CategoryTag label={{ name: 'Groceries', color: 'olive' }} />)

    const name = screen.getByText('Groceries')
    const tag = name.parentElement as HTMLElement
    const dot = tag.firstElementChild as HTMLElement
    expect(tag.className).toMatch(/\binline-flex\b/)
    expect(tag.className).toMatch(/\bitems-baseline\b/)
    expect(tag.className).not.toMatch(/\bitems-center\b/)
    expect(dot.className).toMatch(/\bself-center\b/)
    expect(name.className).toMatch(/\btruncate\b/)
  })
})

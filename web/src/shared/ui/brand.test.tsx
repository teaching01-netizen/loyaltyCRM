import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BrandMark, WarwickMark } from './student'

describe('WarwickMark', () => {
  it('renders the four-blade mark as decorative svg', () => {
    const { container } = render(<WarwickMark />)
    const svg = container.querySelector('svg')
    expect(svg).not.toBeNull()
    expect(svg?.getAttribute('aria-hidden')).toBe('true')
    expect(svg?.querySelectorAll('path')).toHaveLength(4)
  })
})

describe('BrandMark', () => {
  it('pairs the mark with the two-line live-text wordmark', () => {
    const { container } = render(<BrandMark />)
    expect(screen.getByText('Warwick')).toBeInTheDocument()
    expect(screen.getByText('Institute')).toBeInTheDocument()
    expect(container.querySelectorAll('svg')).toHaveLength(1)
  })
})

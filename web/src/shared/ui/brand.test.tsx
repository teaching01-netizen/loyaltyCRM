import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BrandMark, WarwickMark } from './student'

describe('WarwickMark', () => {
  it('renders the official blade artwork as a decorative image', () => {
    const { container } = render(<WarwickMark />)
    const img = container.querySelector('img')
    expect(img).not.toBeNull()
    expect(img?.getAttribute('aria-hidden')).toBe('true')
    expect(img?.getAttribute('src')).toContain('warwick-mark')
  })
})

describe('BrandMark', () => {
  it('pairs the mark with the two-line live-text wordmark', () => {
    const { container } = render(<BrandMark />)
    expect(screen.getByText('Warwick')).toBeInTheDocument()
    expect(screen.getByText('Institute')).toBeInTheDocument()
    expect(container.querySelectorAll('img')).toHaveLength(1)
  })
})

import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BagSpot, BrandMark, CalendarSpot, GiftSpot, LandingSpot, WarwickLogo, WarwickMark } from './student'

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
  it('renders the full original lockup artwork with its name as alt text', () => {
    const { container } = render(<BrandMark />)
    const img = screen.getByAltText('Warwick Institute')
    expect(img).toBeInTheDocument()
    expect(img.getAttribute('src')).toContain('warwick-logo')
    expect(container.querySelectorAll('img')).toHaveLength(1)
  })

  it('WarwickLogo accepts a sizing class for tight spots', () => {
    render(<WarwickLogo className="h-6 w-auto" />)
    expect(screen.getByAltText('Warwick Institute').className).toContain('h-6')
  })
})

describe('spot illustrations', () => {
  it.each([
    ['calendar', <CalendarSpot key="c" />],
    ['gift', <GiftSpot key="g" />],
    ['bag', <BagSpot key="b" />],
    ['landing', <LandingSpot key="l" />],
  ])('renders the %s spot as decorative svg', (_name, node) => {
    const { container } = render(node)
    const svg = container.querySelector('svg')
    expect(svg).not.toBeNull()
    expect(svg?.getAttribute('aria-hidden')).toBe('true')
  })
})

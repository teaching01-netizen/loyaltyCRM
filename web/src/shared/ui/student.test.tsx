import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { MotionConfig } from 'motion/react'
import { describe, expect, it, vi, afterEach } from 'vitest'
import { BalanceNumber, StudentTabs } from './student'

afterEach(() => vi.unstubAllGlobals())

describe('chrome', () => {
  it('renders the balance value and swaps it on change', () => {
    const { rerender } = render(<BalanceNumber value={240} />)
    expect(screen.getByText('240')).toBeInTheDocument()
    rerender(<BalanceNumber value={90} />)
    expect(screen.getByText('90')).toBeInTheDocument()
  })

  it('renders the same content under reduced motion', () => {
    vi.stubGlobal('matchMedia', (q: string) => ({
      matches: q.includes('reduced-motion'),
      media: q,
      addEventListener: () => {},
      removeEventListener: () => {},
    }))
    render(
      <MotionConfig reducedMotion="user">
        <BalanceNumber value={240} />
      </MotionConfig>,
    )
    expect(screen.getByText('240')).toBeInTheDocument()
  })

  it('marks the active student tab', () => {
    render(
      <MemoryRouter initialEntries={['/student/bag']}>
        <StudentTabs />
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: /กระเป๋า/ })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByRole('link', { name: /คลาส/ })).not.toHaveAttribute('aria-current', 'page')
  })

  it('keeps the classes tab lit on a course detail push screen', () => {
    render(
      <MemoryRouter initialEntries={['/student/courses/5']}>
        <StudentTabs />
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: /คลาส/ })).toHaveClass('font-medium')
    expect(screen.getByRole('link', { name: /รางวัล/ })).not.toHaveClass('font-medium')
  })
})
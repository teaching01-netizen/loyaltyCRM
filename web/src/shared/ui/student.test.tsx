import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { MotionConfig } from 'motion/react'
import { describe, expect, it, vi, afterEach } from 'vitest'
import { BalanceNumber, StudentShell, StudentTabs, WarwickPoints } from './student'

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
    expect(screen.getByRole('link', { name: /Bag/ })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByRole('link', { name: /Classes/ })).not.toHaveAttribute('aria-current', 'page')
  })

  it('keeps the tab bar outside the page transition wrapper', () => {
    render(
      <MemoryRouter initialEntries={['/student']}>
        <StudentShell tabs footer={<StudentTabs />}>
          <h1>Home</h1>
        </StudentShell>
      </MemoryRouter>,
    )
    const nav = screen.getByRole('navigation', { name: 'Student menu' })
    // Direct child of main, sibling of the keyed motion wrapper: inside
    // the wrapper every navigation re-animates the bar with the page,
    // which reads as the whole screen shifting on tap.
    expect(nav.parentElement?.tagName).toBe('MAIN')
  })

  it('does not animate the page wrapper on navigation', () => {
    const { container } = render(
      <MemoryRouter initialEntries={['/student']}>
        <StudentShell tabs footer={<StudentTabs />}>
          <h1>Home</h1>
        </StudentShell>
      </MemoryRouter>,
    )
    // The keyed motion wrapper is the only element between main and the
    // page: it must carry no inline animation style (no transform/opacity
    // tween), or every tab tap visibly slides the whole screen.
    const wrapper = container.querySelector('main > div')
    expect(wrapper).not.toBeNull()
    expect(wrapper).not.toHaveAttribute('style')
  })

  it('lights the classes tab on /student itself', () => {
    render(
      <MemoryRouter initialEntries={['/student']}>
        <StudentTabs />
      </MemoryRouter>,
    )
    const classes = screen.getByRole('link', { name: /Classes/ })
    expect(classes).toHaveClass('font-medium')
    // The gliding pill is one measured span on the list, marked active via
    // the link it sits under (jsdom has no layout, so width may be 0).
    expect(classes.querySelector('[data-tab-active="true"]')).not.toBeNull()
    expect(document.querySelector('nav[aria-label="Student menu"] span.bg-surface')).not.toBeNull()
    expect(screen.getByRole('link', { name: /Rewards/ })).not.toHaveClass('font-medium')
  })

  it('badges Bag with the awaiting count and dots Rewards', () => {
    render(
      <MemoryRouter initialEntries={['/student']}>
        <StudentTabs bagCount={2} rewardsAccent />
      </MemoryRouter>,
    )
    const bag = screen.getByRole('link', { name: /Bag/ })
    expect(bag.textContent).toContain('2')
    expect(bag).toHaveAccessibleName(/awaiting pickup/)
    const rewards = screen.getByRole('link', { name: /Rewards/ })
    expect(rewards.querySelector('span.bg-tealdeep')).not.toBeNull()
  })

  it('keeps the classes tab lit on a course detail push screen', () => {
    render(
      <MemoryRouter initialEntries={['/student/courses/5']}>
        <StudentTabs />
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: /Classes/ })).toHaveClass('font-medium')
    expect(screen.getByRole('link', { name: /Rewards/ })).not.toHaveClass('font-medium')
  })
})
describe('Warwick Points', () => {
  it('shows the formatted balance and announces the whole value when it changes', () => {
    const { rerender } = render(<WarwickPoints value={1080} />)
    const balance = screen.getByText('Warwick Points').closest('[aria-live="polite"]')
    expect(balance).toHaveAttribute('aria-atomic', 'true')
    expect(balance).toHaveTextContent('1,080 Warwick Points')
    rerender(<WarwickPoints value={0} />)
    expect(balance).toHaveTextContent(/^0 Warwick Points$/)
  })
})

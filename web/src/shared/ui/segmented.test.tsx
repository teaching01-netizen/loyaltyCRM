import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Segmented, segmentClass, segmentedTrackClass } from './segmented'

const OPTIONS = [
  { value: 'awaiting', label: 'Awaiting' },
  { value: 'delivered', label: 'Delivered' },
  { value: 'rejected', label: 'Rejected' },
]

describe('Segmented', () => {
  it('renders one pill track with a neutral selected tile', () => {
    expect(segmentedTrackClass).toContain('rounded-pill')
    expect(segmentedTrackClass).toContain('bg-subtle')
    expect(segmentedTrackClass).toContain('border-line')
    expect(segmentedTrackClass).toContain('p-1')

    render(<Segmented label="Filter by status" value="awaiting" options={OPTIONS} onChange={() => {}} />)
    const group = screen.getByRole('group', { name: 'Filter by status' })
    expect(group.className).toContain('rounded-pill')
    const selected = screen.getByRole('button', { name: 'Awaiting' })
    expect(selected).toHaveAttribute('aria-pressed', 'true')
    expect(selected.className).toContain('bg-surface')
    expect(selected.className).toContain('shadow-control')
    expect(selected.className).toContain('font-semibold')
    expect(screen.getByRole('button', { name: 'Delivered' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('keeps chip hit heights and the shared focus ring + press scale', () => {
    for (const cls of [segmentClass(true), segmentClass(false)]) {
      expect(cls).toContain('h-11')
      expect(cls).toContain('md:h-8')
      expect(cls).toContain('focus-visible:outline-tealdeep')
      expect(cls).toContain('active:scale-[0.98]')
    }
  })

  it('calls onChange with the chosen value', () => {
    const onChange = vi.fn()
    render(<Segmented label="Filter by status" value="awaiting" options={OPTIONS} onChange={onChange} />)
    fireEvent.click(screen.getByRole('button', { name: 'Delivered' }))
    expect(onChange).toHaveBeenCalledTimes(1)
    expect(onChange).toHaveBeenCalledWith('delivered')
  })
})
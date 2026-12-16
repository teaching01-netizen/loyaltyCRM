import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SearchField, TextInput } from './form'

describe('TextInput adornments', () => {
  it('renders plain (no wrapper) without leading/trailing', () => {
    render(<TextInput id="plain" />)
    const input = screen.getByRole('textbox')
    expect(input.className).not.toContain('pl-9')
    expect(input.parentElement?.className).not.toContain('relative')
  })

  it('pads for leading icon and trailing slot when present', () => {
    render(
      <TextInput
        id="adorned"
        leading={<span data-testid="lead">L</span>}
        trailing={<span data-testid="trail">T</span>}
      />,
    )
    const input = screen.getByRole('textbox')
    expect(screen.getByTestId('lead')).toBeInTheDocument()
    expect(screen.getByTestId('trail')).toBeInTheDocument()
    expect(input.className).toContain('pl-9')
    expect(input.className).toContain('pr-12')
    expect(input.className).toContain('md:pr-9')
  })
})

describe('SearchField', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('emits the query only after the debounce, not per keystroke', () => {
    const onQueryChange = vi.fn()
    render(<SearchField label="Search courses" value="" onQueryChange={onQueryChange} />)
    const input = screen.getByLabelText('Search courses')
    fireEvent.change(input, { target: { value: 'abc' } })
    expect(onQueryChange).not.toHaveBeenCalled()
    act(() => {
      vi.advanceTimersByTime(200)
    })
    expect(onQueryChange).toHaveBeenCalledTimes(1)
    expect(onQueryChange).toHaveBeenCalledWith('abc')
  })

  it('clear button and Escape empty the field through the same debounce', () => {
    const onQueryChange = vi.fn()
    render(<SearchField label="Search courses" value="" onQueryChange={onQueryChange} />)
    const input = screen.getByLabelText('Search courses')
    fireEvent.change(input, { target: { value: 'abc' } })
    act(() => {
      vi.advanceTimersByTime(200)
    })
    fireEvent.click(screen.getByRole('button', { name: 'Clear search' }))
    act(() => {
      vi.advanceTimersByTime(200)
    })
    expect(onQueryChange).toHaveBeenLastCalledWith('')

    fireEvent.change(input, { target: { value: 'xyz' } })
    fireEvent.keyDown(input, { key: 'Escape' })
    act(() => {
      vi.advanceTimersByTime(200)
    })
    expect(onQueryChange).toHaveBeenLastCalledWith('')
    expect((input as HTMLInputElement).value).toBe('')
  })

  it('does not send an obsolete query when navigation replaces pending input', () => {
    const change = vi.fn()
    const { rerender } = render(<SearchField label="Find" value="old" onQueryChange={change} />)
    fireEvent.change(screen.getByLabelText('Find'), { target: { value: 'unfinished' } })
    rerender(<SearchField label="Find" value="restored" onQueryChange={v => change(v)} />)
    act(() => { vi.advanceTimersByTime(200) })
    expect(screen.getByLabelText('Find')).toHaveValue('restored')
    expect(change).not.toHaveBeenCalled()
  })

  it('adopts an external reset (parent clears the query)', () => {
    const onQueryChange = vi.fn()
    const { rerender } = render(
      <SearchField label="Search courses" value="abc" onQueryChange={onQueryChange} />,
    )
    const input = screen.getByLabelText('Search courses') as HTMLInputElement
    expect(input.value).toBe('abc')
    rerender(<SearchField label="Search courses" value="" onQueryChange={onQueryChange} />)
    expect(input.value).toBe('')
  })

  it('does not clobber newer typing when an emitted value round-trips', () => {
    const onQueryChange = vi.fn()
    const { rerender } = render(
      <SearchField label="Search courses" value="" onQueryChange={onQueryChange} />,
    )
    const input = screen.getByLabelText('Search courses')
    fireEvent.change(input, { target: { value: 'abc' } })
    act(() => {
      vi.advanceTimersByTime(200)
    })
    fireEvent.change(input, { target: { value: 'abcd' } })
    // Parent applies the emitted 'abc'; local newer text must survive.
    rerender(<SearchField label="Search courses" value="abc" onQueryChange={onQueryChange} />)
    expect((input as HTMLInputElement).value).toBe('abcd')
  })
})
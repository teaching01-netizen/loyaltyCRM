import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useDebouncedValue } from './use-debounced'

describe('useDebouncedValue', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('passes the first value through and settles updates after the delay', () => {
    const { result, rerender } = renderHook(({ v }) => useDebouncedValue(v, 200), {
      initialProps: { v: 'a' },
    })
    expect(result.current).toBe('a')
    rerender({ v: 'ab' })
    expect(result.current).toBe('a')
    act(() => {
      vi.advanceTimersByTime(199)
    })
    expect(result.current).toBe('a')
    act(() => {
      vi.advanceTimersByTime(1)
    })
    expect(result.current).toBe('ab')
  })

  it('a rapid burst settles once, on the last value', () => {
    const { result, rerender } = renderHook(({ v }) => useDebouncedValue(v, 200), {
      initialProps: { v: '' },
    })
    rerender({ v: 'x' })
    act(() => {
      vi.advanceTimersByTime(100)
    })
    rerender({ v: 'xy' })
    act(() => {
      vi.advanceTimersByTime(100)
    })
    expect(result.current).toBe('')
    act(() => {
      vi.advanceTimersByTime(100)
    })
    expect(result.current).toBe('xy')
  })
})

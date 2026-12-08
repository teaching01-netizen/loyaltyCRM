import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SnackbarViewport, snackbar } from './snackbar'

describe('snackbar', () => {
  beforeEach(() => snackbar.dismiss())
  afterEach(() => {
    vi.useRealTimers()
    snackbar.dismiss()
  })

  it('shows a message and its action, and the action dismisses', async () => {
    const onAction = vi.fn()
    render(<SnackbarViewport />)
    act(() => {
      snackbar.show('ยกเลิกการจองแล้ว · คะแนนคืนแล้ว', { label: 'เลิกทำ', onAction })
    })
    expect(await screen.findByRole('status')).toHaveTextContent('ยกเลิกการจองแล้ว')
    fireEvent.click(screen.getByRole('button', { name: 'เลิกทำ' }))
    expect(onAction).toHaveBeenCalledOnce()
  })

  it('auto-dismisses after the timeout', async () => {
    vi.useFakeTimers()
    render(<SnackbarViewport />)
    act(() => {
      snackbar.show('จองแล้ว')
    })
    expect(screen.getByRole('status')).toBeInTheDocument()
    // Fire the dismiss timer, flush, then drive the exit frames. Under fake
    // timers AnimatePresence leaves the node inert rather than unmounting
    // it on the final frame; inert (out of the a11y tree, unfocusable) is
    // the dismissal contract either way.
    act(() => {
      vi.advanceTimersByTime(6_100)
    })
    act(() => {
      for (let i = 0; i < 10; i++) vi.advanceTimersByTime(100)
    })
    // Live statuses are the non-inert ones (an exiting node is inert).
    const live = () =>
      [...document.querySelectorAll('[role="status"]')].filter((n) => !n.hasAttribute('inert'))
    expect(live()).toHaveLength(0)
    // And the store really cleared: a fresh show is the only live status.
    act(() => {
      snackbar.show('ใหม่')
    })
    expect(live()).toHaveLength(1)
    expect(live()[0]).toHaveTextContent('ใหม่')
  })
})

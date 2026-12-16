import { describe, expect, it, vi } from 'vitest'
import { CHUNK_RELOAD_KEY, CHUNK_RELOAD_WINDOW_MS, recoverable, type ChunkRecovery } from './chunk-recovery'

const NOW = 1_000_000

function harness(opts: { stored?: string; throwOnRead?: boolean; throwOnWrite?: boolean } = {}) {
  const data = new Map<string, string>()
  if (opts.stored !== undefined) data.set(CHUNK_RELOAD_KEY, opts.stored)
  const reload = vi.fn()
  const recovery: ChunkRecovery = {
    now: () => NOW,
    reload,
    storage: {
      getItem: (key) => {
        if (opts.throwOnRead) throw new Error('blocked')
        return data.get(key) ?? null
      },
      setItem: (key, value) => {
        if (opts.throwOnWrite) throw new Error('quota')
        data.set(key, value)
      },
    },
  }
  return { recovery, reload, data }
}

const failure = () => Promise.reject(new Error('Failed to fetch dynamically imported module'))

// A reloading recoverable() never settles (the page is being replaced), so
// give its catch handler a turn to run.
async function settle() {
  await Promise.resolve()
  await Promise.resolve()
}

describe('recoverable chunk loading', () => {
  it('passes a successful load straight through', async () => {
    const { recovery, reload } = harness()
    await expect(recoverable(() => Promise.resolve('page'), recovery)).resolves.toBe('page')
    expect(reload).not.toHaveBeenCalled()
  })

  it('reloads once on the first chunk failure and records the attempt', async () => {
    const { recovery, reload, data } = harness()
    void recoverable(failure, recovery)
    await settle()
    expect(reload).toHaveBeenCalledTimes(1)
    expect(data.get(CHUNK_RELOAD_KEY)).toBe(String(NOW))
  })

  it('shows the route error screen when a reload already failed within the window', async () => {
    const { recovery, reload } = harness({ stored: String(NOW - 5_000) })
    await expect(recoverable(failure, recovery)).rejects.toThrow(/dynamically imported/)
    expect(reload).not.toHaveBeenCalled()
  })

  it('reloads again once the guard window has passed', async () => {
    const { recovery, reload } = harness({ stored: String(NOW - CHUNK_RELOAD_WINDOW_MS - 1) })
    void recoverable(failure, recovery)
    await settle()
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('treats a corrupt guard value as no guard instead of failing the recovery', async () => {
    const { recovery, reload } = harness({ stored: 'not-a-number' })
    void recoverable(failure, recovery)
    await settle()
    expect(reload).toHaveBeenCalledTimes(1)
  })

  // Regression: storage that fails on read used to leave `last` at 0 and
  // reload on every failure, a reload loop for a genuinely broken chunk.
  it('shows the error screen instead of reloading forever when storage cannot be read', async () => {
    const { recovery, reload } = harness({ throwOnRead: true })
    await expect(recoverable(failure, recovery)).rejects.toThrow(/dynamically imported/)
    expect(reload).not.toHaveBeenCalled()
  })

  it('shows the error screen when the guard cannot be written', async () => {
    const { recovery, reload } = harness({ throwOnWrite: true })
    await expect(recoverable(failure, recovery)).rejects.toThrow(/dynamically imported/)
    expect(reload).not.toHaveBeenCalled()
  })

  it('never reloads when no guard storage is available at all', async () => {
    await expect(recoverable(failure, null)).rejects.toThrow(/dynamically imported/)
  })

  it('falls back to the error screen when window.sessionStorage itself is blocked', async () => {
    const original = Object.getOwnPropertyDescriptor(window, 'sessionStorage')
    Object.defineProperty(window, 'sessionStorage', {
      configurable: true,
      get() {
        throw new Error('storage blocked')
      },
    })
    try {
      // A reload attempt would leave the promise pending forever, so a
      // rejection here proves the default path never reloads.
      await expect(recoverable(failure)).rejects.toThrow(/dynamically imported/)
    } finally {
      if (original) Object.defineProperty(window, 'sessionStorage', original)
    }
  })
})

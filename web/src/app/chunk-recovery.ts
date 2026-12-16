// Stale-deploy recovery for lazy chunks. A tab opened before a deploy holds
// old chunk hashes; hashed assets are immutable, so its next navigation asks
// for a file the new bundle no longer has and the import rejects. Reloading
// once picks up the new index and entry -- the normal case resolves
// invisibly. The timestamp guard keeps a genuinely broken chunk from
// reload-looping: a second failure within 30s falls through to the route's
// error screen instead.
//
// When the guard cannot be stored (private mode, blocked or failing storage)
// a reload could never be rate-limited, so the failure falls through to the
// error screen at once instead of reloading forever.
export const CHUNK_RELOAD_KEY = 'chunk-reload-at'
export const CHUNK_RELOAD_WINDOW_MS = 30_000

type GuardStorage = Pick<Storage, 'getItem' | 'setItem'>

export type ChunkRecovery = {
  now: () => number
  reload: () => void
  storage: GuardStorage
}

function browserRecovery(): ChunkRecovery | null {
  try {
    // Reading window.sessionStorage itself throws when storage is blocked.
    const storage = window.sessionStorage
    return { now: () => Date.now(), reload: () => window.location.reload(), storage }
  } catch {
    return null
  }
}

export function recoverable<T>(
  load: () => Promise<T>,
  recovery: ChunkRecovery | null = browserRecovery(),
): Promise<T> {
  return load().catch((error: unknown) => {
    if (!recovery) throw error
    const now = recovery.now()
    let last = 0
    try {
      last = Number(recovery.storage.getItem(CHUNK_RELOAD_KEY) ?? 0)
      if (!Number.isFinite(last)) last = 0
      if (now - last > CHUNK_RELOAD_WINDOW_MS) {
        recovery.storage.setItem(CHUNK_RELOAD_KEY, String(now))
      }
    } catch {
      // Storage unavailable (private mode): show the route's error screen.
      throw error
    }
    if (last === 0 || now - last > CHUNK_RELOAD_WINDOW_MS) {
      recovery.reload()
      // The reload replaces this page; stay pending so Suspense keeps the
      // fallback until it arrives.
      return new Promise<T>(() => {})
    }
    throw error
  })
}

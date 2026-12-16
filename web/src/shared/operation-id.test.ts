import { afterEach, describe, expect, it, vi } from 'vitest'
import { newOperationId } from './operation-id'

const UUID_V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

afterEach(() => vi.unstubAllGlobals())

describe('newOperationId', () => {
  it('uses crypto.randomUUID when the context offers it', () => {
    const randomUUID = vi.fn(() => '11111111-2222-4333-8444-555555555555')
    vi.stubGlobal('crypto', { randomUUID })
    expect(newOperationId()).toBe('11111111-2222-4333-8444-555555555555')
    expect(randomUUID).toHaveBeenCalledTimes(1)
  })

  // Plain HTTP on a LAN: crypto exists, randomUUID does not (secure-context
  // only), getRandomValues does. This is the case that used to throw.
  it('falls back to getRandomValues when randomUUID is unavailable', () => {
    const getRandomValues = vi.fn((array: Uint8Array) => {
      for (let i = 0; i < array.length; i += 1) array[i] = 0xab
      return array
    })
    vi.stubGlobal('crypto', { getRandomValues })
    const id = newOperationId()
    expect(getRandomValues).toHaveBeenCalledTimes(1)
    expect(id).toMatch(UUID_V4)
    // Version and variant bits are overwritten for RFC 4122 compliance.
    expect(id.startsWith('abababab-abab-4bab')).toBe(true)
  })

  it('still produces a valid v4 id when no crypto global exists', () => {
    vi.stubGlobal('crypto', undefined)
    expect(newOperationId()).toMatch(UUID_V4)
  })
})

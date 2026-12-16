// Idempotency keys for staff writes that can be retried (imports, bulk awards
// and deliveries). The server deduplicates on this id, so it must exist on
// every origin the app is served from — including plain HTTP on a school LAN,
// where `crypto.randomUUID` is undefined because it is secure-context only.
// `crypto.getRandomValues` is available in every context, so it carries the
// fallback; Math.random is the last resort for bare test environments.
export function newOperationId(): string {
  const c = typeof crypto !== 'undefined' ? crypto : undefined
  if (c && typeof c.randomUUID === 'function') {
    return c.randomUUID()
  }
  const bytes = new Uint8Array(16)
  if (c && typeof c.getRandomValues === 'function') {
    c.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i += 1) {
      bytes[i] = Math.floor(Math.random() * 256)
    }
  }
  // RFC 4122 version 4: set the version nibble and the variant bits.
  bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x40
  bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

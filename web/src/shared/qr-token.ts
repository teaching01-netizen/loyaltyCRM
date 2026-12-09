// The teacher's QR carries the raw check-in token; a printed or shared code
// may instead carry the full check-in page URL. Both land on the same token —
// extraction is the one place that knows the difference.
export function tokenFromQrText(text: string): string | null {
  const trimmed = text.trim()
  if (!trimmed) return null
  const marker = '/checkin/'
  const at = trimmed.indexOf(marker)
  if (at >= 0) {
    const token = trimmed.slice(at + marker.length).split(/[/?#]/)[0]
    return token || null
  }
  // Raw token: one unbroken string — the issued tokens never contain
  // whitespace or a slash (raw base64url). Anything else is not our code.
  if (/[\s/]/.test(trimmed)) return null
  return trimmed
}

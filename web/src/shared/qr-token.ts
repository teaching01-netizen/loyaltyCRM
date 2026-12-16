// Current classroom codes carry a check-in URL. Older codes carry a raw token. Both land on the same token —
// extraction is the one place that knows the difference.
export function tokenFromQrText(text: string): string | null {
  const trimmed = text.trim()
  if (!trimmed) return null
  const match = trimmed.match(/^(?:https?:\/\/[^/?#\s]+)?\/checkin\/([A-Za-z0-9_-]+)\/?(?:[?#].*)?$/i)
  if (match) return match[1]!
  // Current raw tokens are 42 bytes, encoded as 56 base64url characters.
  // Keep short mixed legacy codes; reject words, links and numeric barcodes.
  // Only the server can verify the signature, expiry and classroom.
  if (/^[A-Za-z0-9_-]{56}$/.test(trimmed)) return trimmed
  return /^[A-Za-z0-9_-]{7,55}$/.test(trimmed) && /[A-Za-z]/.test(trimmed) && /[0-9]/.test(trimmed)
    ? trimmed : null
}

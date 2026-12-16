// Session rows appear on three surfaces (your own account, the staff account
// dialog and the student's device list). All three show the same plain words:
// "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)…" is not a thing a person
// recognises, and an ISO timestamp is not a time a person reads.

// describeDevice names the client and platform from the user agent. A string
// with no known client or platform becomes "Unknown device".
export function describeDevice(userAgent: string): string {
  const ua = userAgent.trim().toLowerCase()
  if (!ua) {
    return 'Unknown device'
  }
  const platform = ua.includes('iphone')
    ? 'iPhone'
    : ua.includes('ipad')
      ? 'iPad'
      : ua.includes('mac os')
        ? 'Mac'
        : ua.includes('windows')
          ? 'Windows'
          : ua.includes('android')
            ? 'Android'
            : ''
  const client = ua.includes('edg/')
    ? 'Edge'
    : ua.includes('chrome')
      ? 'Chrome'
      : ua.includes('safari')
        ? 'Safari'
        : ua.includes('firefox')
          ? 'Firefox'
          : ''
  if (client && platform) {
    return `${client} on ${platform}`
  }
  return client || platform || 'Unknown device'
}

// timeAgo is the last-seen column in the largest unit that reads naturally.
export function timeAgo(at: string): string {
  const elapsed = Date.now() - new Date(at).getTime()
  if (Number.isNaN(elapsed)) {
    return 'recently'
  }
  const minutes = Math.max(0, elapsed / 60_000)
  if (minutes < 2) {
    return 'just now'
  }
  if (minutes < 90) {
    return `${Math.round(minutes)} minutes ago`
  }
  const hours = Math.round(minutes / 60)
  if (hours < 36) {
    return `${hours} hours ago`
  }
  return `${Math.round(hours / 24)} days ago`
}

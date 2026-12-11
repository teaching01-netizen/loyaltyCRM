// One place for the words and numbers a person reads. Two screens that format a
// date differently disagree, and nobody can say which one is right.

export function plural(count: number, one: string, many = `${one}s`): string {
  return count === 1 ? one : many
}

// Gregorian everywhere, the same as the source data.
export function formatDate(value: string): string {
  const date = new Date(`${value}T00:00:00`)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
}

export function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
}

export function formatDateTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const day = date.toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' })
  return `${day} · ${formatTime(value)}`
}

// Age in the row, in the largest unit that reads naturally: "3 hours", "2 days".
// The queue is worked from the front, so age is the one number that decides order.
export function formatAge(hours: number): string {
  if (hours < 1) {
    return 'Under an hour'
  }
  if (hours < 48) {
    const whole = Math.floor(hours)
    return `${whole} ${plural(whole, 'hour')}`
  }
  const days = Math.floor(hours / 24)
  return `${days} ${plural(days, 'day')}`
}

// Points are integers and always carry their sign when a sign is meaningful.
// A grouped number with a separator reads faster on a projector than 4000.
export function formatPoints(points: number): string {
  return points.toLocaleString('en-GB')
}

// formatSigned is the ledger's column: a plus is information, not decoration.
export function formatSigned(points: number): string {
  const sign = points > 0 ? '+' : ''
  return `${sign}${formatPoints(points)}`
}

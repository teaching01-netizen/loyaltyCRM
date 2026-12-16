// A destination is data, never an arbitrary redirect URL. No token, phone,
// student identifier or pending write travels through the sign-in link.
export function studentIdParam(value?: string | null) {
  return value && /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : 0
}

function destination(next: string | null, reward: number) {
  if (next === 'bag') return 'bag'
  if (next === 'rewards') return reward ? 'rewards?reward=' + reward : 'rewards'
  if (next?.startsWith('courses/') && studentIdParam(next.slice(8))) return next
  return ''
}

export function studentDestination(params: URLSearchParams) {
  const path = destination(params.get('next'), studentIdParam(params.get('reward')))
  return path ? '/student/' + path : '/student'
}

export function studentLogin(next: string, reward = 0) {
  const path = destination(next, reward)
  return '/student/login' + (path ? '?next=' + path.replace('?', '&') : '')
}

export function resumeStudent({ pathname, search }: { pathname: string; search: string }, reward?: number) {
  const params = new URLSearchParams(search)
  const next = pathname.startsWith('/checkin/') ? params.get('view') : pathname.replace(/^\/student\//, '').replace(/\/$/, '')
  return studentLogin(next ?? '', reward ?? studentIdParam(params.get('reward')))
}

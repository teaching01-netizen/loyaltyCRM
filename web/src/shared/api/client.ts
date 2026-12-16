import { hasDraft } from '../drafts'
import type { Problem } from './types'

// ProblemError carries the backend's sentence, so a mutation can show exactly what
// failed and what to do next rather than inventing copy on the client.
export class ProblemError extends Error {
  readonly problem: Problem

  constructor(problem: Problem) {
    super(problem.detail)
    this.name = 'ProblemError'
    this.problem = problem
  }

  get code(): string {
    return this.problem.code
  }

  get fields(): Record<string, string> {
    return this.problem.fields ?? {}
  }
}

function readCookie(name: string): string {
  // SEC-015: secure deployments name cookies __Host-<name>; dev over plain
  // HTTP uses the plain name. Try the prefixed name first so both work.
  for (const candidate of [`__Host-${name}`, name]) {
    const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${candidate}=([^;]*)`))
    if (match?.[1]) return decodeURIComponent(match[1])
  }
  return ''
}

// csrfToken reads the double-submit cookie for the door the path belongs
// to: staff mutations echo `csrf`, student/check-in mutations echo
// `student_csrf`. The names are distinct server-side so neither door can
// clobber the other's token in the same browser.
export function csrfToken(path = ''): string {
  return readCookie(path === '/student' || path.startsWith('/student/') || path.startsWith('/checkin/') ? 'student_csrf' : 'csrf')
}

const UNSAFE = new Set(['POST', 'PUT', 'PATCH', 'DELETE'])

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await requestOnce(path, init)
  if (response.status === 204) return undefined as T
  // Manual check-in can return a successful 201 with no body.
  const text = await response.text()
  return text ? JSON.parse(text) as T : undefined as T
}

export async function postBlob(path: string, body: unknown): Promise<Blob> {
  const response = await requestOnce(path, { method: 'POST', body: JSON.stringify(body) })
  return response.blob()
}

async function requestOnce(path: string, init: RequestInit): Promise<Response> {
  const method = (init.method ?? 'GET').toUpperCase()
  const headers = new Headers(init.headers)

  if (init.body && !(init.body instanceof FormData)) {
    headers.set('Content-Type', 'application/json')
  }
  if (UNSAFE.has(method) && !headers.has("X-CSRF-Token")) {
    headers.set('X-CSRF-Token', csrfToken(path))
  }

  const response = await fetch(`/api/v1${path}`, {
    ...init,
    method,
    headers,
    credentials: 'same-origin',
  })

  if (response.status === 401) {
    // A student route reports its own 401: the QR token is the capability and
    // there is no staff login to send a student to. The route decides whether
    // that is /student/login or an inline message, so it is never redirected to
    // the staff door. Only a staff route redirects.
    // The login route's own 401 is a failed password, not an expired session.
    // Redirecting on it wiped the password, the error and nested `next` once per
    // attempt, which is why a wrong password looked like nothing happened.
    if (
      !path.startsWith('/checkin/') &&
      path !== '/student' &&
      !path.startsWith('/student/') &&
      !path.startsWith('/auth/')
    ) {
      const next = encodeURIComponent(window.location.pathname + window.location.search + window.location.hash)
      if (hasDraft()) window.dispatchEvent(new Event('staff-session-ended'))
      else window.location.assign(`/login?next=${next}`)
    }
    if (path.startsWith('/auth/')) {
      const detail = await response.json().catch(() => null)
      if (detail?.detail) throw new ProblemError({ ...detail, status: 401 })
    }
    throw new ProblemError({
      type: 'about:blank',
      title: 'Sign in required',
      status: 401,
      code: 'UNAUTHENTICATED',
      detail: 'Your session ended. Sign in to continue.',
    })
  }

  if (!response.ok) {
    let problem: Problem
    try {
      problem = (await response.json()) as Problem
    } catch {
      problem = {
        type: 'about:blank',
        title: 'Request failed',
        status: response.status,
        code: 'INTERNAL',
        detail: 'Something on our side failed. Try again.',
      }
    }
    throw new ProblemError(problem)
  }

  return response
}

// post and mutate exist so a query hook never has to remember the CSRF header.
export function post<T>(path: string, body?: unknown): Promise<T> {
  return api<T>(path, { method: 'POST', body: body ? JSON.stringify(body) : undefined })
}

export function put<T>(path: string, body?: unknown): Promise<T> {
  return api<T>(path, { method: 'PUT', body: JSON.stringify(body) })
}

export function patch<T>(path: string, body?: unknown): Promise<T> {
  return api<T>(path, { method: 'PATCH', body: JSON.stringify(body) })
}

export function del<T>(path: string, body?: unknown): Promise<T> {
  return api<T>(path, { method: 'DELETE', body: body ? JSON.stringify(body) : undefined })
}

// problemDetail is the one extraction every screen's error copy goes
// through: the server's sentence for a ProblemError, the caller's fallback
// otherwise. Screens never re-derive it.
export function problemDetail(error: unknown, fallback: string): string {
  return error instanceof ProblemError ? error.problem.detail : fallback
}

// uploadFile posts one multipart file (spreadsheet import, image upload).
// The browser sets the multipart Content-Type; the CSRF header rides along
// exactly like a JSON mutation.
export function uploadFile<T>(path: string, file: File): Promise<T> {
  const form = new FormData()
  form.append('file', file)
  return api<T>(path, { method: 'POST', body: form })
}

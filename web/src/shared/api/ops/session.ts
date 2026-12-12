import { api, post } from '../client'
import { beginStudentSession, qk, transitionStudentSession } from '../keys'
import { queryClient } from '../../../app/query-client'
import type { Me, StudentIdentity } from '../types'

// Session operations: the signed-in user the shell reads for the nav and
// any screen that shows or hides a section by permission reads the same
// cached copy from here — one query definition, adopted everywhere (a
// screen needing different options spreads it and overrides, it does not
// restate the key and fetcher).
export const meQuery = {
  queryKey: qk.me(),
  queryFn: () => api<Me>('/auth/me'),
  staleTime: 5 * 60_000,
}

// signOutStaff ends the staff session. The CSRF header rides along via the
// client module's cookie handling, exactly like every other mutation.
export function signOutStaff() {
  return post<void>('/auth/logout')
}

export function signInStaff(email: string, password: string) {
  return post<Me>('/auth/login', { email, password })
}

// A successful student login is a session transition: advance the
// generation and purge the previous student's queries from the production
// client before the new pocket mounts, so B never inherits A's cache.
export async function signInStudent(wcode: string, phone: string) {
  const identity = await post<StudentIdentity>('/student/login', { wcode, phone })
  beginStudentSession(queryClient)
  return identity
}

// Logout ends the local session first (generation advance + purge of the
// production client cancels in-flight reads and orphans old mutation
// callbacks), then tells the server. A failed logout POST still leaves
// the client signed out locally; callers navigate in finally.
export async function signOutStudent() {
  transitionStudentSession(queryClient)
  return post<void>('/student/logout')
}

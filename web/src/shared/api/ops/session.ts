import { api, post } from '../client'
import { qk } from '../keys'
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

export function signInStudent(wcode: string, phone: string) {
  return post<StudentIdentity>('/student/login', { wcode, phone })
}

export function signOutStudent() {
  return post<void>('/student/logout')
}

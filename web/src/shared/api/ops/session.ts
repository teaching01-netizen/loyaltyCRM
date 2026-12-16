import { useQuery } from '@tanstack/react-query'
import { api, post } from '../client'
import { beginStudentSession, qk, transitionStudentSession } from '../keys'
import { queryClient } from '../../../app/query-client'
import type { Me, StudentHome, StudentIdentity } from '../types'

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

// changeStaffPassword rotates the caller's password after proving the
// current one; it is also the one door open to a must-change session.
export function changeStaffPassword(currentPassword: string, newPassword: string) {
  return post<void>('/auth/password/change', { current_password: currentPassword, new_password: newPassword })
}

// A successful student login is a session transition: advance the
// generation and purge the previous student's queries from the production
// client before the new pocket mounts, so B never inherits A's cache.
export async function signInStudent(wcode: string, phone: string, client = queryClient) {
  const identity = await post<StudentIdentity>('/student/login', { wcode, phone })
  beginStudentSession(client)
  return identity
}

// A failed POST may have left the cookie valid. Keep the sign-out action
// available until the server confirms it cleared this device.
export async function signOutStudent(client = queryClient) {
  await post<void>('/student/logout')
  transitionStudentSession(client)
}

// Check the cookie afresh at both entrances. A cached Home can belong to
// someone else on a shared phone; never use it to decide a redirect.
export function useStudentEntry(enabled = true) {
  return useQuery({
    queryKey: ['student', 'entry'],
    queryFn: () => api<StudentHome>('/student/me'),
    enabled, retry: false, staleTime: 0, gcTime: 0, networkMode: 'always', refetchOnWindowFocus: false,
  })
}

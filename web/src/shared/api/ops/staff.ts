import { api, del, patch, post, put } from '../client'
import type { MySession, RoleList, RoleRow, StaffRow } from '../types'

// Staff and role operations: the account list, role assignment, and the
// role catalogue screens.

export function listStaff() {
  return api<{ staff: StaffRow[]; roles: RoleRow[] }>('/staff')
}

// Administrator session control: list another account's sessions and
// end one or all of them.
export function listStaffSessions(userId: string) {
  return api<{ sessions: MySession[] }>(`/staff/${userId}/sessions`)
}

export function revokeStaffSession(userId: string, sessionId: string) {
  return del(`/staff/${userId}/sessions/${encodeURIComponent(sessionId)}`)
}

export function revokeAllStaffSessions(userId: string) {
  return del(`/staff/${userId}/sessions`)
}

export function patchStaff(id: string, body: Record<string, unknown>) {
  return patch(`/staff/${id}`, body)
}

export function createStaff(body: {
  email: string
  full_name: string
  password: string
  role_id: number
}) {
  return post('/staff', body)
}

export function listRoles() {
  return api<RoleList>('/roles')
}

export function createRole(name: string, permissions: readonly string[]) {
  return post<RoleRow>('/roles', { name, permissions })
}

export function updateRolePermissions(roleId: number, permissions: readonly string[]) {
  return put<RoleRow>(`/roles/${roleId}`, { permissions })
}

export function deleteRole(roleId: number) {
  return del(`/roles/${roleId}`)
}
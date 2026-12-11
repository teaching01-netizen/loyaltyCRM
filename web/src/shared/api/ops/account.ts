import { api, del } from '../client'
import type { MySession } from '../types'

// Account operations: the signed-in user's own browser sessions.

export function listMySessions() {
  return api<{ sessions: MySession[] }>('/account/sessions')
}

export function revokeMySession(sessionId: string) {
  return del(`/account/sessions/${encodeURIComponent(sessionId)}`)
}
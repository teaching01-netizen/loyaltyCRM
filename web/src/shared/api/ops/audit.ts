import { api } from '../client'
import type { AuditEntry } from '../types'

// Audit log operations: the filtered entry list and its action vocabulary.

export function listAudit(entity: string, action: string, entityId: string, after?: number) {
  const cursor = after !== undefined ? `&after=${after}` : ''
  return api<{ entries: AuditEntry[] }>(
    `/audit?entity=${encodeURIComponent(entity)}&action=${encodeURIComponent(action)}&entity_id=${encodeURIComponent(entityId)}${cursor}`,
  )
}

export function listAuditActions() {
  return api<{ actions: string[] }>('/audit/actions')
}
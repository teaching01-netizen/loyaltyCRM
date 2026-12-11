import { api } from '../client'
import type { AuditEntry } from '../types'

// Audit log operations: the filtered entry list and its action vocabulary.

export function listAudit(entity: string, action: string, entityId: string) {
  return api<{ entries: AuditEntry[] }>(
    `/audit?entity=${encodeURIComponent(entity)}&action=${encodeURIComponent(action)}&entity_id=${encodeURIComponent(entityId)}`,
  )
}

export function listAuditActions() {
  return api<{ actions: string[] }>('/audit/actions')
}
import { api } from '../client'
import type { AuditEntry } from '../types'

// Audit log operations: the filtered entry list and its action vocabulary.

export function listAudit(
  entity: string,
  action: string,
  entityId: string,
  page: number,
  limit: number,
) {
  const params = new URLSearchParams({ entity, action, entity_id: entityId, page: String(page), limit: String(limit) })
  return api<{ entries: AuditEntry[]; total?: number }>(`/audit?${params}`)
}

export function listAuditActions() {
  return api<{ actions: string[] }>('/audit/actions')
}
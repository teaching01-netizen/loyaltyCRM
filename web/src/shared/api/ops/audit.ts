import { api } from '../client'
import type { AuditEntry } from '../types'

// Audit log operations: the filtered entry list and its action vocabulary.

export function listAudit(
  entity: string,
  action: string,
  entityId: string,
  after?: number,
  limit?: number,
) {
  const cursor = after !== undefined ? `&after=${after}` : ''
  const pageSize = limit !== undefined ? `&limit=${limit}` : ''
  return api<{ entries: AuditEntry[] }>(
    `/audit?entity=${encodeURIComponent(entity)}&action=${encodeURIComponent(action)}&entity_id=${encodeURIComponent(entityId)}${cursor}${pageSize}`,
  )
}

export function listAuditActions() {
  return api<{ actions: string[] }>('/audit/actions')
}
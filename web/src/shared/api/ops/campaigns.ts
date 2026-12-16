import { api, post, put } from '../client'
import type { BulkFailure, Campaign } from '../types'

// Campaign operations: list, create/edit, and the bulk award endpoint.

export function listCampaigns(kind?: string) {
  return api<{ campaigns: Campaign[] }>(`/campaigns${kind ? `?kind=${kind}` : ''}`)
}

export function createCampaign(body: Record<string, unknown>) {
  return post('/campaigns', body)
}

export function updateCampaign(campaignId: number, body: Record<string, unknown>) {
  return put(`/campaigns/${campaignId}`, body)
}

// One ledger award for a campaign, as the Give-points sheet lists it.
// Defined here rather than in types.ts, which is frozen for the parity wave.
export type CampaignRecipient = {
  entry_id: number
  student_id: string
  wcode: string
  full_name: string
  points: number
  by: string
  at: string
}

export type CampaignRecipientsPage = {
  total?: number
  recipients: CampaignRecipient[]
  next_cursor: number | null
}

export function listCampaignRecipients(campaignId: number, page: number, limit: number, q: string) {
  const params = new URLSearchParams()
  if (limit !== undefined) params.set('limit', String(limit))
  params.set('page', String(page))
  if (q) params.set('q', q)
  const qs = params.toString()
  return api<CampaignRecipientsPage>(`/campaigns/${campaignId}/recipients${qs ? '?' + qs : ''}`)
}

export function awardCampaignPoints(campaignId: number, studentIds: string[], operationID: string) {
  return post<{ awarded: string[]; failed: BulkFailure[] }>(`/campaigns/${campaignId}/awards`, {
    student_ids: studentIds,
    operation_id: operationID,
  })
}
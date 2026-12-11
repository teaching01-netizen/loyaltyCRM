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

export function awardCampaignPoints(campaignId: number, studentIds: string[]) {
  return post<{ awarded: string[]; failed: BulkFailure[] }>(`/campaigns/${campaignId}/awards`, {
    student_ids: studentIds,
  })
}
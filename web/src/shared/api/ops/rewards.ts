import { api, post, put } from '../client'
import type { BulkOutcome, RedemptionsPage, Reward } from '../types'

// Reward catalogue and redemption queue operations.

export function listRewards(query: string, page?: number, limit?: number) {
  return api<{ rewards: Reward[]; total?: number }>(`/rewards?q=${encodeURIComponent(query)}${page ? `&page=${page}&limit=${limit}` : ''}`)
}

export function createReward(body: Record<string, unknown>) {
  return post('/rewards', body)
}

export function updateReward(rewardId: number, body: Record<string, unknown>) {
  return put(`/rewards/${rewardId}`, body)
}

export type RedemptionFilters = { rewardId?: string; from?: string; to?: string }

export function listRedemptions(
  status: string,
  query: string,
  limit: number,
  page: number,
  filters: RedemptionFilters = {},
) {
  const params = new URLSearchParams({ status, q: query, limit: String(limit) })
  params.set('page', String(page))
  if (filters.rewardId) params.set('reward_id', filters.rewardId)
  if (filters.from) params.set('from', filters.from)
  if (filters.to) params.set('to', filters.to)
  return api<RedemptionsPage>(`/redemptions?${params.toString()}`)
}

export function deliverRedemptions(redemptionIds: number[], operationId: string) {
  return post<BulkOutcome>('/redemptions/deliver', { redemption_ids: redemptionIds, operation_id: operationId })
}

export function rejectRedemption(redemptionId: number, reason: string) {
  return post(`/redemptions/${redemptionId}/reject`, { reason })
}
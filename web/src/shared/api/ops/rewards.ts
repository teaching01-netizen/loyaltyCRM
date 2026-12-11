import { api, post, put } from '../client'
import type { BulkOutcome, RedemptionsPage, Reward } from '../types'

// Reward catalogue and redemption queue operations.

export function listRewards(query: string) {
  return api<{ rewards: Reward[] }>(`/rewards?q=${encodeURIComponent(query)}`)
}

export function createReward(body: Record<string, unknown>) {
  return post('/rewards', body)
}

export function updateReward(rewardId: number, body: Record<string, unknown>) {
  return put(`/rewards/${rewardId}`, body)
}

export function listRedemptions(status: string, query: string, limit: number, after?: number) {
  return api<RedemptionsPage>(
    `/redemptions?status=${status}&q=${encodeURIComponent(query)}&limit=${limit}` +
      (after ? `&after=${after}` : ''),
  )
}

export function deliverRedemptions(redemptionIds: number[]) {
  return post<BulkOutcome>('/redemptions/deliver', { redemption_ids: redemptionIds })
}

export function rejectRedemption(redemptionId: number, reason: string) {
  return post(`/redemptions/${redemptionId}/reject`, { reason })
}
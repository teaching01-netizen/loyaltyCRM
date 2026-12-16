import { api, del, post, uploadFile } from '../client'
import type { AdjustmentPreset, Campaign, CourseList, MovementList, Student } from '../types'

// Points operations: balances, the global movement screen, adjustment
// presets, and a student's manual adjustment.

export function listBalances(query: string, limit: number, page: number) {
  const params = new URLSearchParams({ limit: String(limit), page: String(page) })
  if (query) params.set('q', query)
  return api<{ students: Student[]; total?: number }>(`/points/balances?${params}`)
}

export function listCampaignsForPoints() {
  return api<{ campaigns: Campaign[] }>('/campaigns')
}

export function listCoursesForPoints() {
  return api<CourseList>('/courses')
}

export function listMovement(qs: string) {
  return api<MovementList>(`/points/movement${qs ? `?${qs}` : ''}`)
}

export function listPresets() {
  return api<{ presets: AdjustmentPreset[] }>('/points/presets')
}

export function createPreset(reason: string, points: number) {
  return post('/points/presets', { reason, points })
}

export function deletePreset(presetId: number) {
  return del(`/points/presets/${presetId}`)
}

export interface BulkAdjustSkip {
  wcode: string
  reason: string
}

export interface BulkAdjustResult {
  applied: number
  skipped: BulkAdjustSkip[]
}

export function importStudentsForPreset(presetId: number, file: File, operationId: string) {
  return uploadFile<BulkAdjustResult>(
    '/points/presets/' + presetId + '/adjustments/import?operation_id=' + encodeURIComponent(operationId),
    file,
  )
}

export function adjustStudent(
  studentId: string,
  operationId: string,
  body: { preset_id: number } | { points: number; reason: string },
) {
  return post(`/students/${studentId}/adjustments`, { ...body, operation_id: operationId })
}
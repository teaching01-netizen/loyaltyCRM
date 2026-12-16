import { api, postBlob, post, uploadFile } from '../client'
import type { MigrationApply, MigrationJobs, MigrationUpload, SyncJob } from '../types'

// Migration & Sync operations (doc 09): bundle export download, bundle
// upload/apply, legacy sync jobs, and the merged job history.

export function exportBundle(from: string, to: string): Promise<Blob> {
  return postBlob('/migration/export', { from, to })
}

export function uploadBundle(file: File) {
  return uploadFile<MigrationUpload>('/migration/upload', file)
}

export function applyUpload(uploadId: string) {
  return post<MigrationApply>(`/migration/upload/${encodeURIComponent(uploadId)}/apply`)
}

export function startSync() {
  return post<{ job_id: number; status: string }>('/migration/sync')
}

export function startFullSync() {
  return post<{ job_id: number; status: string }>('/migration/full-sync')
}

export function getSyncJob(jobId: number) {
  return api<SyncJob>(`/migration/sync/${jobId}`)
}

export function applySync(jobId: number) {
  return post<MigrationApply>(`/migration/sync/${jobId}/apply`)
}

export function listMigrationJobs(q: string, page: number, limit: number) {
  return api<MigrationJobs>(`/migration/jobs?${new URLSearchParams({q, page: String(page), limit: String(limit)})}`)
}
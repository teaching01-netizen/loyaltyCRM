import { api, csrfToken, post, uploadFile } from '../client'
import type { MigrationApply, MigrationJobs, MigrationUpload, SyncJob } from '../types'

// Migration & Sync operations (doc 09): bundle export download, bundle
// upload/apply, legacy sync jobs, and the merged job history.

export function exportBundle(from: string, to: string): Promise<Blob> {
  return fetch('/api/v1/migration/export', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken() },
    body: JSON.stringify({ from, to }),
  }).then(async (res) => {
    if (!res.ok) {
      // Problem+json like every other surface: surface the server's sentence.
      const problem = (await res.json().catch(() => null)) as { detail?: string } | null
      throw new Error(problem?.detail ?? 'The bundle export failed. Try again.')
    }
    return res.blob()
  })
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

export function listMigrationJobs() {
  return api<MigrationJobs>('/migration/jobs')
}
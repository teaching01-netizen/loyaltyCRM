import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AdminMigrationRoute } from './admin-migration'
import { SnackbarViewport } from '../shared/snackbar'

const entities = [
  { entity: 'students', total: 3, new_count: 1, changed_count: 1, conflict_count: 1, quarantined_count: 0 },
  { entity: 'ledger', total: 9, new_count: 9, changed_count: 0, conflict_count: 0, quarantined_count: 1 },
]

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <AdminMigrationRoute />
      <SnackbarViewport />
    </QueryClientProvider>,
  )
}

describe('Migration & sync page', () => {
  it('exports, uploads with a dry-run report, applies, and syncs', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path === '/migration/jobs') {
        return { status: 200, body: { jobs: [], sync_configured: true } }
      }
      if (method === 'POST' && path === '/migration/export') {
        return { status: 200, body: {} }
      }
      if (method === 'POST' && path === '/migration/upload') {
        return { status: 201, body: { upload_id: 'up-1', entities, quarantine: [{ entity: 'ledger', key: '102', reason: 'zero-points ledger row' }] } }
      }
      if (method === 'POST' && path === '/migration/upload/up-1/apply') {
        return { status: 200, body: { batch_id: 5, entities: [{ entity: 'students', applied: 2, failed: false }], failures: [] } }
      }
      if (method === 'POST' && path === '/migration/sync') {
        return { status: 202, body: { job_id: 7, status: 'running' } }
      }
      if (method === 'GET' && path === '/migration/sync/7') {
        return {
          status: 200,
          body: {
            job_id: 7, kind: 'sync', status: 'completed', stage: 'completed',
            started_at: '2026-01-05T00:00:00Z', error: '',
            report: { entities, quarantine: [] },
          },
        }
      }
      if (method === 'POST' && path === '/migration/sync/7/apply') {
        return { status: 200, body: { batch_id: 0, entities: [{ entity: 'students', applied: 1, failed: false }], failures: [] } }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()

    // Export downloads a bundle for today's range.
    fireEvent.click(await screen.findByRole('button', { name: /Download bundle/ }))
    const exportCall = await screen.findByText(/Bundle downloaded/)
    expect(exportCall).toBeTruthy()
    expect(calls.some((c) => c.path === '/migration/export' && c.method === 'POST')).toBe(true)

    // Upload shows the dry-run classification before anything is applied.
    const input = screen.getByLabelText('Bundle file')
    const file = new File(['zip-bytes'], 'warwick-data-20260105.zip', { type: 'application/zip' })
    // uploadFile sends FormData; the stub parses JSON bodies only, so teach
    // it to accept the bundle upload by path regardless of body shape.
    fireEvent.change(input, { target: { files: [file] } })
    expect(await screen.findByText(/zero-points ledger row/)).toBeTruthy()
    expect(screen.getByText('students')).toBeTruthy()

    // Apply needs the inline confirmation first.
    fireEvent.click(screen.getByRole('button', { name: /Apply bundle/ }))
    fireEvent.click(await screen.findByRole('button', { name: /Yes, apply/ }))
    expect(await screen.findByText(/Applied 2 rows/)).toBeTruthy()

    // Sync starts, polls to completion, and its report renders.
    fireEvent.click(screen.getByRole('button', { name: /Sync now/ }))
    expect(await screen.findByText(/Job 7: completed/)).toBeTruthy()
    fireEvent.click(await screen.findByRole('button', { name: /Apply sync/ }))
    fireEvent.click(await screen.findByRole('button', { name: /Yes, apply sync/ }))
    expect(await screen.findByText(/Applied 1 rows/)).toBeTruthy()
  })

  it('starts a full-sync rebuild and renders its summary and harvest stats', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/migration/jobs') {
        return { status: 200, body: { jobs: [], sync_configured: true, rebuild_configured: true } }
      }
      if (method === 'POST' && path === '/migration/full-sync') {
        return { status: 202, body: { job_id: 9, status: 'running' } }
      }
      if (method === 'GET' && path === '/migration/sync/9') {
        return {
          status: 200,
          body: {
            job_id: 9, kind: 'fullsync', status: 'completed', stage: 'completed',
            started_at: '2026-01-05T00:00:00Z', error: '',
            report: {
              entities, quarantine: [],
              summary: 'rebuilt into checkin_rebuild: 1 staff credentials',
              harvest: { requests: 42, retries: 1, cache_hits: 10, details_fetched: 7, media_fetched: 2, media_cache_hits: 3, deleted_keys: 0, elapsed_seconds: 12 },
            },
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    const rebuildBtn = await screen.findByRole('button', { name: /Full sync \(rebuild\)/ })
    await waitFor(() => expect(rebuildBtn).not.toBeDisabled())
    fireEvent.click(rebuildBtn)
    fireEvent.click(await screen.findByRole('button', { name: /Yes, rebuild everything/ }))
    expect(await screen.findByText(/Job 9: completed/)).toBeTruthy()
    expect(await screen.findByText(/rebuilt into checkin_rebuild/)).toBeTruthy()
    expect(await screen.findByText(/Harvest: 42 requests/)).toBeTruthy()
  })

  it('shows live motion state while a sync is running', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/migration/jobs') {
        return { status: 200, body: { jobs: [], sync_configured: true, rebuild_configured: true } }
      }
      if (method === 'POST' && path === '/migration/sync') {
        return { status: 202, body: { job_id: 11, status: 'running' } }
      }
      if (method === 'GET' && path === '/migration/sync/11') {
        return {
          status: 200,
          body: {
            job_id: 11, kind: 'sync', status: 'running', stage: 'harvesting details',
            started_at: new Date().toISOString(), error: '',
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    const syncBtn = await screen.findByRole('button', { name: /Sync now/ })
    await waitFor(() => expect(syncBtn).not.toBeDisabled())
    fireEvent.click(syncBtn)
    // Indeterminate progress bar announces the running job.
    expect(await screen.findByRole('progressbar')).toBeTruthy()
    // Stepper marks Details as the current step.
    const current = document.querySelector('li[aria-current="step"]')
    expect(current?.textContent).toContain('Details')
    // Stage text and the running button label stay legible.
    expect(await screen.findByText(/harvesting details/)).toBeTruthy()
    expect(await screen.findByRole('button', { name: /Running/ })).toBeTruthy()
  })
  it('disables sync when the server has no legacy credentials', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/migration/jobs') {
        return { status: 200, body: { jobs: [], sync_configured: false } }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    expect((await screen.findAllByText(/not configured on this server/)).length).toBeGreaterThan(0)
    expect(screen.getByRole('button', { name: /Sync now/ })).toBeDisabled()
  })
})
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem, type StubResponse } from '../test/fetch-stub'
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
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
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
            job_id: 7, apply_ready: true, kind: 'sync', status: 'completed', stage: 'completed',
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
    expect(calls.some(c=>c.path==='/migration/export')).toBe(false)
    fireEvent.click(await screen.findByText('Export sensitive data'))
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
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
        return { status: 200, body: { jobs: [], sync_configured: true, rebuild_configured: true } }
      }
      if (method === 'POST' && path === '/migration/full-sync') {
        return { status: 202, body: { job_id: 9, status: 'running' } }
      }
      if (method === 'POST' && path === '/migration/sync/9/apply') {
        return { status: 200, body: { entities: [{ entity: 'students', applied: 3, failed: false }], failures: [] } }
      }
      if (method === 'GET' && path === '/migration/sync/9') {
        return {
          status: 200,
          body: {
            job_id: 9, apply_ready: true, kind: 'fullsync', status: 'completed', stage: 'completed',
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
    fireEvent.click(await screen.findByText('Apply sync'))
    expect(await screen.findByText(/eligible changes from job 9/)).toBeVisible()
    fireEvent.click(await screen.findByText('Yes, apply sync'))
    expect(await screen.findByText(/Applied 3 rows/)).toBeVisible()
  })

  it('shows live motion state while a sync is running', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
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
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
        return { status: 200, body: { jobs: [], sync_configured: false } }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    expect((await screen.findAllByText(/not configured on this server/)).length).toBeGreaterThan(0)
    expect(screen.getByRole('button', { name: /Sync now/ })).toBeDisabled()
  })

  it('clears the prior report, confirmation and result on a new selection, and a failed validation leaves nothing applyable', async () => {
    let releaseB: (() => void) | undefined
    let uploads = 0
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
        return { status: 200, body: { jobs: [], sync_configured: true } }
      }
      if (method === 'POST' && path === '/migration/upload') {
        uploads += 1
        if (uploads === 1) {
          return { status: 201, body: { upload_id: 'up-1', entities, quarantine: [{ entity: 'ledger', key: '101', reason: 'A bundle row' }] } }
        }
        return new Promise<StubResponse>((resolve) => {
          releaseB = () => resolve(problem(400, 'bundle B is invalid'))
        })
      }
      if (method === 'POST' && path === '/migration/upload/up-1/apply') {
        return { status: 200, body: { batch_id: 5, entities: [{ entity: 'students', applied: 2, failed: false }], failures: [] } }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    const input = screen.getByLabelText('Bundle file')
    fireEvent.change(input, { target: { files: [new File(['a'], 'a.zip')] } })
    expect(await screen.findByText(/A bundle row/)).toBeTruthy()
    fireEvent.change(input, {target:{files:[new File(['other'],'other.zip')]}})
    fireEvent.click(await screen.findByText('Cancel'))
    expect(uploads).toBe(1)
    expect(screen.getByText(/A bundle row/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: /Apply bundle/ }))
    fireEvent.click(await screen.findByRole('button', { name: /Yes, apply/ }))
    expect(await screen.findByText(/Applied 2 rows/)).toBeTruthy()
    const applyCountBefore = calls.filter((c) => c.method === 'POST' && c.path.endsWith('/apply')).length
    expect(applyCountBefore).toBe(1)
    fireEvent.change(input, { target: { files: [new File(['b'], 'b.zip')] } })
    expect(screen.queryByText(/A bundle row/)).not.toBeInTheDocument()
    expect(screen.queryByText(/Applied 2 rows/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Apply bundle/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Yes, apply/ })).not.toBeInTheDocument()
    await waitFor(() => expect(releaseB).toBeDefined())
    releaseB?.()
    expect(await screen.findByText(/bundle B is invalid/)).toBeTruthy()
    expect(screen.queryByText(/A bundle row/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Apply bundle/ })).not.toBeInTheDocument()
    expect(calls.filter((c) => c.method === 'POST' && c.path.endsWith('/apply'))).toHaveLength(applyCountBefore)
  })

  it('ignores a slow validation that finishes after a newer bundle was selected, and applies only the reviewed upload', async () => {
    let releaseA: (() => void) | undefined
    let uploads = 0
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
        return { status: 200, body: { jobs: [], sync_configured: true } }
      }
      if (method === 'POST' && path === '/migration/upload') {
        uploads += 1
        if (uploads === 1) {
          return new Promise<StubResponse>((resolve) => {
            releaseA = () => resolve({ status: 201, body: { upload_id: 'up-1', entities, quarantine: [{ entity: 'ledger', key: '101', reason: 'A late row' }] } })
          })
        }
        return { status: 201, body: { upload_id: 'up-2', entities, quarantine: [{ entity: 'ledger', key: '102', reason: 'B current row' }] } }
      }
      if (method === 'POST' && path === '/migration/upload/up-2/apply') {
        return { status: 200, body: { batch_id: 6, entities: [{ entity: 'students', applied: 2, failed: false }], failures: [] } }
      }
      if (method === 'POST' && path === '/migration/upload/up-1/apply') {
        return { status: 200, body: { batch_id: 7, entities: [{ entity: 'students', applied: 9, failed: false }], failures: [] } }
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    const input = screen.getByLabelText('Bundle file')
    fireEvent.change(input, { target: { files: [new File(['a'], 'a.zip')] } })
    fireEvent.change(input, { target: { files: [new File(['b'], 'b.zip')] } })
    expect(await screen.findByText(/B current row/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Apply bundle/ }))
    releaseA?.()
    await act(async () => { await new Promise((r) => setTimeout(r, 0)) })
    expect(screen.queryByText(/A late row/)).not.toBeInTheDocument()
    expect(screen.getByText(/B current row/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Yes, apply/ }))
    expect(await screen.findByText(/Applied 2 rows/)).toBeTruthy()
    expect(calls.filter((c) => c.method === 'POST' && c.path.endsWith('/apply')).map((c) => c.path)).toEqual(['/migration/upload/up-2/apply'])
  })

  it('submits only one apply for a duplicate confirmation and blocks bundle selection while applying', async () => {
    let releaseApply: (() => void) | undefined
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/migration/jobs?')) {
        return { status: 200, body: { jobs: [], sync_configured: true } }
      }
      if (method === 'POST' && path === '/migration/upload') {
        return { status: 201, body: { upload_id: 'up-1', entities, quarantine: [{ entity: 'ledger', key: '101', reason: 'A bundle row' }] } }
      }
      if (method === 'POST' && path === '/migration/upload/up-1/apply') {
        return new Promise<StubResponse>((resolve) => {
          releaseApply = () => resolve({ status: 200, body: { batch_id: 5, entities: [{ entity: 'students', applied: 2, failed: false }], failures: [] } })
        })
      }
      return problem(404, 'not stubbed')
    })
    renderPage()
    const input = screen.getByLabelText('Bundle file')
    fireEvent.change(input, { target: { files: [new File(['a'], 'a.zip')] } })
    expect(await screen.findByText(/A bundle row/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Apply bundle/ }))
    const yes = await screen.findByRole('button', { name: /Yes, apply/ })
    fireEvent.click(yes)
    fireEvent.click(yes)
    await waitFor(() => expect(screen.getByLabelText('Bundle file')).toBeDisabled())
    const uploadsBefore = calls.filter((c) => c.method === 'POST' && c.path === '/migration/upload').length
    fireEvent.change(input, { target: { files: [new File(['c'], 'c.zip')] } })
    expect(calls.filter((c) => c.method === 'POST' && c.path === '/migration/upload')).toHaveLength(uploadsBefore)
    expect(screen.getByText(/A bundle row/)).toBeInTheDocument()
    await waitFor(() => expect(releaseApply).toBeDefined())
    releaseApply?.()
    expect(await screen.findByText(/Applied 2 rows/)).toBeTruthy()
    expect(calls.filter((c) => c.method === 'POST' && c.path.endsWith('/apply')).map((c) => c.path)).toEqual(['/migration/upload/up-1/apply'])
  })
})
it('recovers an old rebuild without applying it or hiding quarantine rows', async () => {
  const id = '353a76ce-028b-4129-bdbc-6d4f025b5158'
  const { calls } = stubFetch(path => {
    if (path.startsWith('/migration/jobs?')) return {status:200,body:{jobs:[{kind:'fullsync',id:12,status:'completed',at:'2026-01-01T00:00:00Z'}]}}
    if (path === '/migration/sync/12') return {status:200,body:{
      job_id:12,kind:'fullsync',status:'completed',stage:'completed',started_at:'2026-01-01T00:00:00Z',
      report:{entities,quarantine:Array.from({length:31},(_,i)=>({entity:'student',key:id,reason:'Refusal '+(i+1)}))}
    }}
    return problem(404,'not stubbed')
  })
  renderPage()
  fireEvent.click(await screen.findByText('View rebuild 12'))
  fireEvent.click(await screen.findByRole('button',{name:'Page 4'}))
  expect(await screen.findByText(/Refusal 31/)).toBeVisible()
  expect(document.body.textContent).not.toContain(id)
  expect(screen.queryByText('Apply sync')).toBeNull()
  expect(calls.every(c=>c.method==='GET')).toBe(true)
})

it('paginates job history',async()=>{
 const jobs=Array.from({length:50},(_,id)=>({id,kind:'sync',status:'done',at:'2026-01-01T00:00:00Z'}))
 stubFetch(()=>({status:200,body:{jobs:jobs.slice(0,10),total:50}}))
 renderPage()
 expect(await screen.findByText('Showing 1–10 of 50')).toBeVisible()
})

// Regression: the history list is fetched when a job starts (status
// "running") and never re-fetched when the polled job finished, so the
// history row kept claiming a completed job was still running.
it('refreshes the job history when the polled job reaches a terminal state', async () => {
  let historyCalls = 0
  const { calls } = stubFetch((path, method) => {
    if (method === 'GET' && path.startsWith('/migration/jobs?')) {
      historyCalls += 1
      const jobs =
        historyCalls === 1
          ? []
          : [
              {
                id: 21,
                kind: 'sync',
                status: historyCalls === 2 ? 'running' : 'completed',
                at: '2026-01-05T00:00:00Z',
                summary: historyCalls === 2 ? '' : 'sync 21 finished',
              },
            ]
      return { status: 200, body: { jobs, sync_configured: true } }
    }
    if (method === 'POST' && path === '/migration/sync') {
      return { status: 202, body: { job_id: 21, status: 'running' } }
    }
    if (method === 'GET' && path === '/migration/sync/21') {
      return {
        status: 200,
        body: {
          job_id: 21,
          kind: 'sync',
          status: 'completed',
          stage: 'completed',
          started_at: '2026-01-05T00:00:00Z',
          error: '',
          report: { entities, quarantine: [] },
        },
      }
    }
    return problem(404, 'not stubbed')
  })
  renderPage()
  const sync = await screen.findByRole('button', { name: /Sync now/ })
  await waitFor(() => expect(sync).not.toBeDisabled())
  fireEvent.click(sync)
  expect(await screen.findByText(/Job 21: completed/)).toBeTruthy()
  expect(await screen.findByText(/sync 21 finished/)).toBeTruthy()
  expect(calls.filter((c) => c.method === 'GET' && c.path.startsWith('/migration/jobs?')).length).toBeGreaterThanOrEqual(3)
})

it('saves automatic sync only after an administrator chooses a mode and interval', async () => {
  const { calls } = stubFetch((path, method) => {
    if (path.startsWith('/migration/jobs?')) return { status: 200, body: { jobs: [], sync_configured: true } }
    if (path === '/migration/schedule' && method === 'GET') {
      return { status: 200, body: { mode: 'off', minutes: 60, revision: 4 } }
    }
    if (path === '/migration/schedule' && method === 'POST') return { status: 200, body: {} }
    return problem(404, 'not stubbed')
  })
  renderPage()
  const mode = await screen.findByLabelText('Sync mode')
  expect(screen.getByRole('button', { name: 'Save schedule' })).toBeDisabled()
  fireEvent.change(mode, { target: { value: 'safe' } })
  fireEvent.change(screen.getByLabelText('Interval in minutes'), { target: { value: '30' } })
  expect(calls.every(call => call.method === 'GET')).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: 'Save schedule' }))
  expect(await screen.findByText('Schedule saved.')).toBeVisible()
  expect(calls.find(call => call.method === 'POST')?.body).toEqual({ mode: 'safe', minutes: 30, revision: 4 })
})

it('requires a reviewed snapshot and explicit confirmation for a full import of an older rebuild', async () => {
  const digest = 'a'.repeat(64)
  const { calls } = stubFetch(path => {
    if (path.startsWith('/migration/jobs?')) return { status: 200, body: { jobs: [{ kind: 'fullsync', id: 1, status: 'completed', at: '2026-01-01T00:00:00Z' }] } }
    if (path === '/migration/sync/1') return { status: 200, body: {
      job_id: 1, kind: 'fullsync', status: 'completed', stage: 'completed', started_at: '2026-01-01T00:00:00Z',
      report: { entities, quarantine: [] },
    } }
    if (path.startsWith('/migration/full-sync/1/')) return { status: 200, body: {
      job_id: 1, digest, course_matches: [{ id: '9', live: 'Local Math', rebuilt: 'Math', live_dates: '2026', rebuilt_dates: '2026' }], applied: path.endsWith('/apply'), additions: { users: 4, redemptions: 15, points_ledger: 90 },
    } }
    return problem(404, 'not stubbed')
  })
  renderPage()
  fireEvent.click(await screen.findByText('View rebuild 1'))
  fireEvent.click(await screen.findByText('Review full import'))
  const apply = await screen.findByRole('button', { name: 'Apply everything' })
  expect(apply).toBeDisabled()
  expect(calls.some(call => call.path.endsWith('/apply'))).toBe(false)
  expect(screen.getByText('Local Math')).toBeVisible()
  expect(screen.getByLabelText(/I reviewed the snapshot date/)).toBeDisabled()
  fireEvent.click(screen.getByLabelText(/ID 9 is the same course/))
  fireEvent.click(screen.getByLabelText(/I reviewed the snapshot date/))
  fireEvent.click(apply)
  expect(await screen.findByText('Full import applied')).toBeVisible()
  expect(calls.find(call => call.path === '/migration/full-sync/1/apply')?.body).toEqual({ digest, matched_courses: ['9'] })
})

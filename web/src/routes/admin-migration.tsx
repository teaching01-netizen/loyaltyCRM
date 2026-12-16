import { LocalList, Pagination, pageSize } from '../shared/ui/pagination'
import { useDiscard } from '../shared/ui/dialog'
import { useEffect, useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'

import {
  applySync,
  applyUpload,
  exportBundle,
  getSyncJob,
  listMigrationJobs,
  startFullSync,
  startSync,
  uploadBundle,
} from '../shared/api/ops/migration'
import { FullMerge } from './full-merge'
import { SyncSchedule } from './sync-schedule'
import { post, problemDetail } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import { SearchField, ConfirmDialog } from '../shared/ui/form'
import { queryGate } from '../shared/ui/async'
import { snackbar } from '../shared/snackbar'
import type {
  MigrationApply,
  MigrationEntityCount,
  MigrationQuarantine,
  MigrationUpload,
  SyncJob,
} from '../shared/api/types'
import { Button } from '../shared/ui/button'

// Migration & sync (doc 09): export this system's data as a bundle other
// instances can upload, upload a bundle back with a dry-run diff before
// anything moves, and pull the delta from the legacy Warwick site. The
// server is the authority (PermAdministrator on every route); this page
// only hides what the API would refuse anyway.

// Bangkok calendar day (YYYY-MM-DD) offset from today, for the presets.
// The server reads the same strings in Asia/Bangkok.
function bangkokDay(offsetDays = 0): string {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: 'Asia/Bangkok',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(new Date())
  const get = (t: string) => Number(parts.find((p) => p.type === t)?.value ?? 0)
  const base = Date.UTC(get('year'), get('month') - 1, get('day'))
  return new Date(base + offsetDays * 86_400_000).toISOString().slice(0, 10)
}

function downloadBlob(blob: Blob, filename: string) {
  if (typeof URL.createObjectURL !== 'function') return
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

function ReportTable({
  entities,
  quarantine,
}: {
  entities: MigrationEntityCount[]
  quarantine?: MigrationQuarantine[]
}) {
  return (
    <div className="mt-4">
      <div className="overflow-x-auto">
        <LocalList rows={entities} label="Search entities" placeholder="Entity name"
          text={row => row.entity}>{visible => (
          <table className="w-full text-left text-sub">
            <thead>
              <tr className="border-b border-line text-secondary">
                <th className="py-2 pr-3 font-medium">Entity</th>
                <th className="py-2 pr-3 font-medium">Rows</th>
                <th className="py-2 pr-3 font-medium">New</th>
                <th className="py-2 pr-3 font-medium">Changed</th>
                <th className="py-2 pr-3 font-medium">Conflict</th>
                <th className="py-2 font-medium">Quarantined</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((e, i) => (
                <tr
                  key={e.entity}
                  className="border-b border-line animate-fade-in"
                  style={{ animationDelay: `${Math.min(i * 35, 420)}ms`, animationFillMode: 'both' }}
                >
                  <td className="py-2 pr-3">{e.entity}</td>
                  <td className="py-2 pr-3 num">{e.total}</td>
                  <td className="py-2 pr-3 num">{e.new_count}</td>
                  <td className="py-2 pr-3 num">{e.changed_count}</td>
                  <td className="py-2 pr-3 num">{e.conflict_count}</td>
                  <td className="py-2 num">{e.quarantined_count}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}</LocalList>
      </div>
      {quarantine && quarantine.length > 0 ? (
        <div className="mt-3 max-h-48 overflow-y-auto">
          <p className="text-sub font-medium text-ink">Quarantined rows</p>
          <LocalList rows={quarantine.map((q, i) => ({ ...q, index: i }))} label="Search quarantined rows" placeholder="Entity or reason"
            text={row => `${row.entity} ${row.reason}`}>{visible => (
            <ul className="mt-1 list-none space-y-1">
              {visible.map((q, i) => (
                <li key={`${q.entity}:${q.key}:${i}`} className="text-sub text-secondary">
                  <span className="font-medium text-body">{q.entity}</span> <span className="num whitespace-nowrap">{/[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}/i.test(q.key) ? `Record ${q.index + 1}` : q.key}</span> — {q.reason}
                </li>
              ))}
            </ul>
          )}</LocalList>
        </div>
      ) : null}
    </div>
  )
}

// --- job motion (doc 10 follow-up: Apple-style state communication) -------
// Occasional actions (a sync is clicked rarely), so motion earns its place:
// press feedback (shared Button), spring entrances for confirm panels, a
// live stepper/bar while running, and a drawn check on completion. All
// transform/opacity, existing theme tokens, reduced-motion collapses them
// globally in theme.css.

function SuccessCheck({ className = 'h-3.5 w-3.5' }: { className?: string }) {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true" className={className}>
      <path
        d="M4 10.5l4 4 8-9"
        stroke="currentColor"
        strokeWidth={2.2}
        strokeLinecap="round"
        strokeLinejoin="round"
        pathLength={20}
        strokeDasharray={20}
        className="animate-check-draw"
      />
    </svg>
  )
}

const SYNC_STEPS = ['Logging in', 'Lists', 'Movements', 'Details', 'Transforming', 'Checking']
const FULL_STEPS = ['Preparing', 'Logging in', 'Lists', 'Movements', 'Details & media', 'Transforming', 'Loading']

function stepIndexFor(job: SyncJob): { steps: string[]; current: number } {
  const full = job.kind === 'fullsync'
  const steps = full ? FULL_STEPS : SYNC_STEPS
  if (job.status === 'completed') return { steps, current: steps.length }
  const stage = (job.stage || '').toLowerCase()
  const at = (needle: string, idx: number) => (stage.startsWith(needle) ? idx : -1)
  let current = -1
  if (full) {
    current = Math.max(
      at('preflight', 0), at('starting', 0),
      at('logging in', 1), at('resolving', 1),
      at('harvesting lists', 2),
      at('harvesting movements', 3),
      at('harvesting details', 4), at('harvesting media', 4),
      at('transforming', 5),
      at('loading', 6), at('gates', 6), at('reporting', 6),
    )
  } else {
    current = Math.max(
      at('logging in', 0), at('resolving', 0),
      at('harvesting lists', 1),
      at('harvesting movements', 2),
      at('harvesting details', 3),
      at('transforming', 4),
      at('diffing', 5),
    )
  }
  return { steps, current: Math.max(0, current) }
}

function formatElapsed(totalSeconds: number): string {
  const s = Math.max(0, Math.floor(totalSeconds))
  const m = Math.floor(s / 60)
  const rem = s % 60
  return m > 0 ? `${m}:${String(rem).padStart(2, '0')}` : `${rem}s`
}

function JobProgress({ job }: { job: SyncJob }) {
  const running = job.status === 'running'
  const [nowMs, setNowMs] = useState(() => Date.now())
  useEffect(() => {
    if (!running) return
    const id = setInterval(() => setNowMs(Date.now()), 1000)
    return () => clearInterval(id)
  }, [running])
  const startedMs = Date.parse(job.started_at)
  const finishedMs = job.finished_at ? Date.parse(job.finished_at) : NaN
  const elapsed = running
    ? formatElapsed((nowMs - startedMs) / 1000)
    : Number.isFinite(finishedMs) && Number.isFinite(startedMs)
      ? formatElapsed((finishedMs - startedMs) / 1000)
      : null
  const { steps, current: mapped } = stepIndexFor(job)
  const completed = job.status === 'completed'
  // Monotonic step: a generic stage text must never send the tracker
  // backwards within one job.
  const seenRef = useRef({ jobID: -1, step: -1 })
  if (seenRef.current.jobID !== job.job_id) seenRef.current = { jobID: job.job_id, step: -1 }
  if (mapped > seenRef.current.step) seenRef.current.step = mapped
  const current = completed ? steps.length : Math.max(mapped, seenRef.current.step)

  return (
    <div className="animate-rise-in">
      <p className="flex items-center gap-2 text-sub text-secondary" role="status">
        {running ? (
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full bg-tealdeep animate-mig-pulse" />
        ) : completed ? (
          <span aria-hidden="true" className="shrink-0 text-tealdeep animate-badge-pop"><SuccessCheck className="h-4 w-4" /></span>
        ) : (
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full bg-red" />
        )}
        <span>
          Job {job.job_id}: {job.status}
          {job.stage ? (
            <span key={job.stage} className="animate-fade-in"> — {job.stage}</span>
          ) : null}
          {running ? ' (checking again every 2 seconds)' : ''}
          {elapsed ? ` · ${running ? `${elapsed} elapsed` : `took ${elapsed}`}` : ''}
        </span>
      </p>
      <ol className="mt-3 flex items-start overflow-x-auto pb-1" aria-label="Job progress">
        {steps.map((label, i) => {
          const done = completed || i < current
          const isCurrent = running && i === current
          const isFailedHere = job.status === 'failed' && i === current
          return (
            <li key={label} aria-current={isCurrent ? 'step' : undefined} className="flex min-w-0 items-center first:shrink-0">
              {i > 0 ? (
                <span aria-hidden="true" className="relative mx-2 h-px min-w-4 flex-1 overflow-hidden bg-line sm:min-w-8">
                  <span
                    className="absolute inset-0 origin-left bg-tealdeep transition-transform duration-300 ease-spring"
                    style={{ transform: done ? 'scaleX(1)' : 'scaleX(0)' }}
                  />
                </span>
              ) : null}
              <span className="flex items-center gap-1.5">
                <span
                  aria-hidden="true"
                  className={[
                    'flex h-5 w-5 shrink-0 items-center justify-center rounded-full border',
                    done
                      ? 'border-tealdeep bg-tealdeep text-surface'
                      : isFailedHere
                        ? 'border-red bg-red/10'
                        : isCurrent
                          ? 'border-tealdeep'
                          : 'border-line bg-surface',
                  ].join(' ')}
                >
                  {done ? (
                    <SuccessCheck className="h-3 w-3" />
                  ) : isCurrent ? (
                    <span className="h-1.5 w-1.5 rounded-full bg-tealdeep animate-mig-pulse" />
                  ) : isFailedHere ? (
                    <span className="h-1.5 w-1.5 rounded-full bg-red" />
                  ) : null}
                </span>
                <span
                  className={[
                    'whitespace-nowrap text-[11px] leading-tight',
                    done ? 'text-secondary' : isCurrent || isFailedHere ? 'font-medium text-ink' : 'text-muted',
                  ].join(' ')}
                >
                  {label}
                </span>
              </span>
            </li>
          )
        })}
      </ol>
      <div
        role="progressbar"
        aria-label={running ? `Job ${job.status}${job.stage ? ` — ${job.stage}` : ''}` : `Job ${job.status}`}
        aria-valuetext={running ? `${elapsed ?? '0s'} elapsed` : job.status}
        className="mt-2 h-1 overflow-hidden rounded-full bg-line"
      >
        {running ? (
          <div className="h-full w-1/3 rounded-full bg-tealdeep animate-mig-bar" />
        ) : (
          <div
            className={`h-full w-full origin-left rounded-full transition-transform duration-300 ease-spring ${job.status === 'failed' ? 'bg-red' : 'bg-tealdeep'}`}
            style={{ transform: completed ? 'scaleX(1)' : 'scaleX(0.12)' }}
          />
        )}
      </div>
    </div>
  )
}
function ApplySummary({ result }: { result: MigrationApply }) {
  const applied = result.entities.reduce((n, e) => n + e.applied, 0)
  return (
    <p className="mt-3 flex items-center gap-1.5 text-sub text-secondary animate-rise-in" role="status">
      {result.failures.length === 0 ? (
        <span aria-hidden="true" className="shrink-0 text-tealdeep"><SuccessCheck /></span>
      ) : null}
      <span>Applied {applied} rows
      {result.failures.length > 0 ? `; ${result.failures.length} entit${result.failures.length === 1 ? 'y' : 'ies'} failed (${result.failures.join('; ')})` : ''}
      {result.batch_id ? ` (batch ${result.batch_id})` : ''}.</span>
    </p>
  )
}

export function AdminMigrationRoute() {
  const queryClient = useQueryClient()
  const [preset, setPreset] = useState<'today' | 'yesterday' | 'week' | 'custom'>('today')
  const [from, setFrom] = useState(() => bangkokDay(0))
  const [to, setTo] = useState(() => bangkokDay(0))
  const [notice, setNotice] = useState<string | null>(null)
  const discard = useDiscard('Replacing this bundle will discard the current review. No changes will be applied.')
  const [uploadReport, setUploadReport] = useState<MigrationUpload | null>(null)
  const [confirmExport,setConfirmExport] = useState(false)
  const [confirmUpload, setConfirmUpload] = useState(false)
  const [applyResult, setApplyResult] = useState<MigrationApply | null>(null)
  const [syncJobId, setSyncJobId] = useState<number | null>(null)
  const [confirmSync, setConfirmSync] = useState(false)
  const [confirmFullSync, setConfirmFullSync] = useState(false)
  const [syncApplyResult, setSyncApplyResult] = useState<MigrationApply | null>(null)
  const jobAnchorRef = useRef<HTMLDivElement | null>(null)
  const seenJobRef = useRef<number | null>(null)
  // Bundle-selection generation: only the latest selection may publish a
  // report or apply. reviewedUploadRef captures the upload_id shown when
  // the operator opened confirmation, so Apply can never submit a report
  // that replaced the reviewed one. applyingRef is set synchronously, so a
  // duplicate click before the pending rerender cannot submit twice.
  const uploadGenerationRef = useRef(0)
  const reviewedUploadRef = useRef<string | null>(null)
  const applyingRef = useRef(false)

  const [jobQuery, setJobQuery] = useState('')
  const [historyPage, setHistoryPage] = useState(1)
  const jobs = useQuery({
    queryKey: [...qk.migrationJobs(), jobQuery, historyPage],
    placeholderData: keepPreviousData,
    queryFn: () => listMigrationJobs(jobQuery, historyPage, pageSize),
  })
  const syncConfigured = jobs.data?.sync_configured ?? false
  const rebuildConfigured = jobs.data?.rebuild_configured ?? false

  const syncJob = useQuery({
    queryKey: qk.migrationSync(syncJobId),
    queryFn: () => getSyncJob(syncJobId as number),
    enabled: syncJobId !== null,
    refetchInterval: (query) => (query.state.data?.status === 'running' ? 2000 : false),
  })

  const invalidateJobs = () => void queryClient.invalidateQueries({ queryKey: qk.migrationJobs() })
  const fail = (err: unknown, fallback: string) => setNotice(problemDetail(err, fallback))

  const exportMut = useMutation({
    onSettled: () => setConfirmExport(false),
    mutationFn: () => exportBundle(from, to),
    onSuccess: (blob) => {
      const stamp = from.replaceAll('-', '') === to.replaceAll('-', '')
        ? from.replaceAll('-', '')
        : `${from.replaceAll('-', '')}-${to.replaceAll('-', '')}`
      downloadBlob(blob, `warwick-data-${stamp}.zip`)
      snackbar.show('Bundle downloaded. It contains student phone numbers — keep it somewhere safe.')
      invalidateJobs()
    },
    onError: (err) => fail(err, 'The bundle export failed. Try again.'),
  })

  const uploadMut = useMutation({
    mutationFn: (input: { file: File; generation: number }) => uploadBundle(input.file),
    onSuccess: (report, input) => {
      if (input.generation !== uploadGenerationRef.current) return
      setNotice(null)
      setUploadReport(report)
      setConfirmUpload(false)
      reviewedUploadRef.current = null
      setApplyResult(null)
    },
    onError: (err, input) => {
      if (input.generation !== uploadGenerationRef.current) return
      fail(err, 'That bundle could not be read. Nothing was imported.')
    },
  })

  const applyUploadMut = useMutation({
    mutationFn: (uploadId: string) => applyUpload(uploadId),
    onSuccess: (res, uploadId) => {
      if (reviewedUploadRef.current !== uploadId) return
      setApplyResult(res)
      setConfirmUpload(false)
      reviewedUploadRef.current = null
      snackbar.show(res.failures.length ? 'Bundle partially applied. Review the failed entries.' : 'Bundle applied.')
      invalidateJobs()
    },
    onError: (err, uploadId) => {
      if (reviewedUploadRef.current !== uploadId) return
      fail(err, 'The bundle could not be applied.')
    },
    onSettled: () => {
      applyingRef.current = false
    },
  })

  const startSyncMut = useMutation({
    mutationFn: () => startSync(),
    onSuccess: (res) => {
      setSyncJobId(res.job_id)
      setSyncApplyResult(null)
      setConfirmSync(false)
      invalidateJobs()
    },
    onError: (err) => fail(err, 'The sync could not be started.'),
  })

  const startFullSyncMut = useMutation({
    mutationFn: () => startFullSync(),
    onSuccess: (res) => {
      setSyncJobId(res.job_id)
      setConfirmSync(false)
      setSyncApplyResult(null)
      setConfirmFullSync(false)
      invalidateJobs()
    },
    onError: (err) => fail(err, 'The full sync could not be started.'),
  })

  const cancelSync = useMutation({
    mutationFn: (id: number) => post(`/migration/sync/${id}/cancel`),
    onSuccess: () => void syncJob.refetch(),
    onError: err => fail(err, 'Could not cancel the sync.'),
  })

  const applySyncMut = useMutation({
    mutationFn: () => applySync(syncJobId as number),
    onSuccess: (res) => {
      setSyncApplyResult(res)
      void syncJob.refetch()
      setConfirmSync(false)
      snackbar.show(res.failures.length ? 'Sync partially applied. Review the failed entries.' : 'Sync changes applied.')
      invalidateJobs()
    },
    onError: (err) => fail(err, 'The sync changes could not be applied.'),
  })

  const pickPreset = (p: typeof preset) => {
    setPreset(p)
    if (p === 'today') {
      setFrom(bangkokDay(0))
      setTo(bangkokDay(0))
    } else if (p === 'yesterday') {
      setFrom(bangkokDay(-1))
      setTo(bangkokDay(-1))
    } else if (p === 'week') {
      setFrom(bangkokDay(-6))
      setTo(bangkokDay(0))
    }
  }

  const job: SyncJob | undefined = syncJob.data
  const jobRunning = job?.status === 'running'
  const changingJob = startSyncMut.isPending || startFullSyncMut.isPending || applySyncMut.isPending
  const jobPending = syncJobId !== null && syncJob.isPending

  // When a job starts, bring its live progress into view (smooth unless
  // the user prefers reduced motion). Guarded: jsdom has no scrollIntoView.
  useEffect(() => {
    if (!job || seenJobRef.current === job.job_id) return
    seenJobRef.current = job.job_id
    const reduce = typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    jobAnchorRef.current?.scrollIntoView?.({ behavior: reduce ? 'auto' : 'smooth', block: 'center' })
  }, [job])

  // The history list is fetched when a job starts (still "running") and is
  // not live. Once the polled job reaches a terminal state, refresh the
  // history once so its row cannot keep claiming the job is running.
  const reportedJob = useRef('')
  useEffect(() => {
    if (!job) return
    const key = `${job.job_id}:${job.status}`
    if (reportedJob.current === key) return
    reportedJob.current = key
    if (job.status !== 'running') invalidateJobs()
  }, [job])

  return (
    <section data-staff-dirty={uploadMut.isPending || Boolean(uploadReport && !applyResult) || applySyncMut.isPending || startSyncMut.isPending || startFullSyncMut.isPending}>
      {discard.dialog}
      <h1 className="text-xl">Migration &amp; sync</h1>
      <p className="mt-1 text-sub text-secondary">
        Move this system&apos;s data as a bundle, or pull the latest delta from the old Warwick site.
        Bundles contain student phone numbers and staff password hashes — administrators only.
      </p>

      {notice ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {notice}
        </p>
      ) : null}
      {jobs.isError && queryGate(jobs, "migration history")}

      {/* Export */}
      <div className="mt-8 border-t border-line pt-6">
        <h2 className="text-base font-medium text-ink">Export today&apos;s data</h2>
        <p className="mt-1 text-sub text-secondary">
          One zip: manifest with hashes, one CSV per entity, and a media index — every row created or
          changed in this system during the range (Asia/Bangkok days).
        </p>
        <div className="mt-4 flex flex-wrap items-end gap-2">
          {(
            [
              ['today', 'Today'],
              ['yesterday', 'Yesterday'],
              ['week', 'Last 7 days'],
              ['custom', 'Custom'],
            ] as const
          ).map(([key, label]) => (
            <Button
              key={key}
              size="sm"
              variant={preset === key ? 'primary' : 'secondary'}
              onClick={() => pickPreset(key)}
            >
              {label}
            </Button>
          ))}
          <input
            type="date"
            aria-label="Export from"
            value={from}
            onChange={(e) => {
              setPreset('custom')
              setFrom(e.target.value)
            }}
            className="h-11 md:h-10 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          />
          <input
            type="date"
            aria-label="Export to"
            value={to}
            onChange={(e) => {
              setPreset('custom')
              setTo(e.target.value)
            }}
            className="h-11 md:h-10 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          />
          <Button
            size="sm"
            pending={exportMut.isPending}
            pendingLabel="Preparing…"
            onClick={() => setConfirmExport(true)}
          >
            Download bundle
          </Button>
        </div>
      </div>

      {/* Upload */}
      <div className="mt-8 border-t border-line pt-6">
        <h2 className="text-base font-medium text-ink">Upload a bundle</h2>
        <p className="mt-1 text-sub text-secondary">
          Uploading only checks the bundle and shows what would change. Nothing is written until you apply.
        </p>
        <div className="mt-4 flex flex-wrap items-center gap-2">
          <input
            type="file"
            accept=".zip"
            aria-label="Bundle file"
            disabled={applyUploadMut.isPending}
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
              if (!file || applyingRef.current || applyUploadMut.isPending) return
              discard.request(Boolean(uploadReport && !applyResult), () => {
                uploadGenerationRef.current += 1
                const generation = uploadGenerationRef.current
                // Clear the previous bundle's report, confirmation and result
                // immediately: until this generation validates, nothing from
                // the prior bundle is applyable.
                setNotice(null)
                setUploadReport(null)
                setConfirmUpload(false)
                reviewedUploadRef.current = null
                setApplyResult(null)
                uploadMut.mutate({ file, generation })
              })
            }}
            className="text-sub text-body"
          />
          {uploadMut.isPending ? <span className="text-sub text-secondary">Checking bundle…</span> : null}
        </div>
        {uploadReport ? (
          <>
            <ReportTable entities={uploadReport.entities} quarantine={uploadReport.quarantine} />
            {applyResult ? (
              <ApplySummary result={applyResult} />
            ) : confirmUpload ? (
              <div className="mt-4 flex flex-wrap items-center gap-2 animate-rise-in">
                <p className="text-sub text-body">Apply this bundle? Conflicts and quarantined rows are skipped.</p>
                <Button
                  size="sm"
                  pending={applyUploadMut.isPending}
                  pendingLabel="Applying…"
                  onClick={() => {
                    const uploadId = reviewedUploadRef.current
                    if (!uploadId || applyingRef.current) return
                    applyingRef.current = true
                    applyUploadMut.mutate(uploadId)
                  }}
                >
                  Yes, apply
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    setConfirmUpload(false)
                    reviewedUploadRef.current = null
                  }}
                >
                  Cancel
                </Button>
              </div>
            ) : (
              <div className="mt-4">
                <Button
                  size="sm"
                  onClick={() => {
                    if (!uploadReport) return
                    reviewedUploadRef.current = uploadReport.upload_id
                    setConfirmUpload(true)
                  }}
                >
                  Apply bundle
                </Button>
              </div>
            )}
          </>
        ) : null}
      </div>

      {/* Sync */}
      <div className="mt-8 border-t border-line pt-6">
        <h2 className="text-base font-medium text-ink">Sync from the old Warwick site</h2>
        <p className="mt-1 text-sub text-secondary">
          Harvests the legacy site and reports the delta against this system. Rows edited here since the
          last sync are conflicts and are never overwritten. Applying a sync covers students, courses,
          campaigns, enrolments, sessions and check-ins; points history stays a full reload.
        </p>
        <div className="mt-4 flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            disabled={changingJob || jobPending || !syncConfigured || (jobRunning && job?.kind !== 'sync')}
            pending={startSyncMut.isPending || (jobRunning && job?.kind === 'sync')}
            pendingLabel={jobRunning ? 'Running…' : 'Starting…'}
            onClick={() => startSyncMut.mutate()}
          >
            Sync now
          </Button>
          {jobs.data && !syncConfigured ? (
            <span className="text-sub text-secondary">
              Legacy sync is not configured on this server (OLD_SITE_* env unset).
            </span>
          ) : null}
        </div>
        {jobRunning && job?.kind === 'sync' && <Button size="sm" variant="secondary" disabled={cancelSync.isPending}
          onClick={() => cancelSync.mutate(job.job_id)}>Cancel sync</Button>}
        {syncJobId !== null && queryGate(syncJob, 'the sync report')}
        {job ? (
          <div className="mt-3" ref={jobAnchorRef}>
            <JobProgress job={job} />
            {job.status === 'failed' && job.error ? (
              <p className="mt-1 text-sub text-red">{job.error}</p>
            ) : null}
            {job.report?.summary ? (
              <p className="mt-1 text-sub text-secondary" role="status">
                {job.report.summary}
              </p>
            ) : null}
            {job.report?.harvest ? (
              <p className="mt-1 text-sub text-secondary">
                Harvest: {job.report.harvest.requests} requests · {job.report.harvest.retries} retries ·{' '}
                {job.report.harvest.details_fetched} details fetched · {job.report.harvest.cache_hits} cache
                hits · {job.report.harvest.media_fetched} media fetched · {job.report.harvest.media_cache_hits}{' '}
                media hits · {job.report.harvest.elapsed_seconds}s
              </p>
            ) : null}
            {job.report ? (
              <div key={job.job_id + '-' + job.status} className="animate-rise-in">
                {job.report.balance_differences?.length ? (
                  <details className="my-3 text-sub">
                    <summary className="cursor-pointer">{job.report.balance_differences.length} point balances differ. Apply sync leaves live balances unchanged.</summary>
                    <div className="mt-2 max-h-64 overflow-auto">
                      <LocalList rows={job.report.balance_differences} label="Search balance differences" placeholder="Student"
                        text={row => row.student}>{visible => (
                        <table className="w-full text-left">
                          <thead><tr><th>Student</th><th>Old site</th><th>Rebuilt</th></tr></thead>
                          <tbody>{visible.map(row => (
                            <tr key={row.student}><td>{row.student}</td><td>{row.legacy}</td><td>{row.rebuilt}</td></tr>
                          ))}</tbody>
                        </table>
                      )}</LocalList>
                    </div>
                  </details>
                ) : null}
                <ReportTable entities={job.report.entities} quarantine={job.report.quarantine} />
                {(job.kind === 'sync' || job.kind === 'fullsync') && job.status === 'completed' && !syncJob.isError && !syncJob.isFetching && !startSyncMut.isPending && !startFullSyncMut.isPending ? (
                  syncApplyResult ? (
                    <ApplySummary result={syncApplyResult} />
                  ) : job.applied_at ? (
                    <p role="status">Applied {new Date(job.applied_at).toLocaleString()}</p>
                  ) : !job.apply_ready ? (
                    <p className="mt-3 text-sub">The safe sync preview expired or is unavailable. Use Sync now for a fresh comparison.</p>
                  ) : confirmSync ? (
                    <div className="mt-4 flex flex-wrap items-center gap-2 animate-rise-in">
                      <p className="text-sub text-body">Apply eligible changes from job {job.job_id} to this site? Local edits, points, rewards, redemptions and staff accounts stay unchanged.</p>
                      <Button size="sm" pending={applySyncMut.isPending} pendingLabel="Applying…" onClick={() => applySyncMut.mutate()}>
                        Yes, apply sync
                      </Button>
                      <Button size="sm" variant="secondary" onClick={() => setConfirmSync(false)}>
                        Cancel
                      </Button>
                    </div>
                  ) : (
                    <div className="mt-4">
                      <Button size="sm" onClick={() => setConfirmSync(true)}>
                        Apply sync
                      </Button>
                    </div>
                  )
                ) : null}
                {job.kind === 'fullsync' && job.status === 'completed' && (
                  <FullMerge key={job.job_id} id={job.job_id} disabled={changingJob || syncJob.isError || confirmSync} />
                )}
              </div>
            ) : null}
          </div>
        ) : null}
      </div>

      <SyncSchedule configured={syncConfigured} busy={changingJob || jobRunning}
        onView={id => { setConfirmSync(false); setSyncApplyResult(null); setSyncJobId(id) }} />

      {/* Full sync rebuild (doc 10 appendix A) */}
      <div className="mt-8 border-t border-line pt-6">
        <h2 className="text-base font-medium text-ink">Full sync (rebuild from the old site)</h2>
        <p className="mt-1 text-sub text-secondary">
          Builds a separate copy in an empty database. Choose Review full import to include points,
          rewards, redemptions, media and staff. Apply sync merges only eligible class and student data.
        </p>
        {confirmFullSync ? (
          <div className="mt-4 flex flex-wrap items-center gap-2 animate-rise-in">
            <p className="text-sub text-body">
              Start a full rebuild into the empty target database? The live data stays as it is.
            </p>
            <Button size="sm" disabled={changingJob || jobPending || jobRunning} pending={startFullSyncMut.isPending} pendingLabel="Starting…" onClick={() => startFullSyncMut.mutate()}>
              Yes, rebuild everything
            </Button>
            <Button size="sm" variant="secondary" onClick={() => setConfirmFullSync(false)}>
              Cancel
            </Button>
          </div>
        ) : (
          <div className="mt-4 flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              disabled={changingJob || jobPending || !rebuildConfigured || !syncConfigured || (jobRunning && job?.kind !== 'fullsync')}
              pending={startFullSyncMut.isPending || (jobRunning && job?.kind === 'fullsync')}
              pendingLabel={jobRunning ? 'Rebuilding…' : 'Starting…'}
              onClick={() => setConfirmFullSync(true)}
            >
              Full sync (rebuild)
            </Button>
            {jobs.data && !rebuildConfigured ? (
              <span className="text-sub text-secondary">
                Full sync is not configured on this server (rebuild target database unset).
              </span>
            ) : null}
          </div>
        )}
      </div>

      {/* History */}
      <div className="mt-8 border-t border-line pt-6">
        <h2 className="text-base font-medium text-ink">Job history</h2>
        {jobs.data && jobs.data.jobs.length === 0 ? (
          <p className="mt-2 text-sub text-secondary">{jobQuery ? 'No matching jobs.' : 'No exports, uploads or syncs yet.'}</p>
        ) : null}
        <div className="mt-4 max-w-search">
          <SearchField label="Search job history" placeholder="Type, ID, status or staff name" value={jobQuery}
            onQueryChange={value => { setJobQuery(value); setHistoryPage(1) }} />
        </div>
        {jobs.isPlaceholderData && <p role="status">Updating jobs…</p>}
        {jobs.isPending && queryGate(jobs, 'migration history')}
        <ConfirmDialog open={confirmExport} title="Download sensitive data?"
          description={`Export ${from} to ${to}, including phone numbers and hashes. Anyone with the file can read the exported records.`}
          busy={exportMut.isPending} confirmLabel="Export sensitive data" onConfirm={() => exportMut.mutate()} onClose={() => setConfirmExport(false)} />
        <ul className="mt-2" inert={jobs.isPlaceholderData || undefined} aria-busy={jobs.isPlaceholderData}>
          {jobs.data?.jobs.map((j) => (
            <li key={`${j.kind}-${j.id}`} className="border-b border-line py-3">
              <div className="flex flex-wrap items-baseline gap-x-2">
                <p className="text-base font-medium text-ink">{j.kind}</p>
                {(j.kind === 'sync' || j.kind === 'fullsync') && <Button size="xs" variant="secondary" disabled={changingJob || jobRunning}
                  onClick={() => { setConfirmSync(false); setSyncApplyResult(null); setSyncJobId(j.id) }}>View {j.kind === 'fullsync' ? 'rebuild' : 'sync'} {j.id}</Button>}
                <p className="text-sub text-secondary">{j.actor_name || 'The system'}</p>
                <div className="flex-1" />
                <p className="num text-sub text-secondary">{new Date(j.at).toLocaleString()}</p>
              </div>
              <p className="mt-0.5 text-sub text-secondary">
                {j.status}
                {j.summary ? ` · ${j.summary}` : ''}
              </p>
            </li>
          ))}
        </ul>
        <Pagination page={historyPage} onPage={setHistoryPage} total={jobs.data?.total} disabled={jobs.isPlaceholderData} />
      </div>
    </section>
  )
}
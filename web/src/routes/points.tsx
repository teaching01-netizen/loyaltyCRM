import { snackbar } from '../shared/snackbar'
import { meQuery } from '../shared/api/ops/session'
import { useCursorPages, useFilter, useListContext } from '../shared/use-filter'
import { useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { createPreset, deletePreset, importStudentsForPreset, listBalances, listCampaignsForPoints, listCoursesForPoints, listMovement, listPresets } from '../shared/api/ops/points'
import type { BulkAdjustResult } from '../shared/api/ops/points'
import { qk } from '../shared/api/keys'

import { formatDateTime } from '../shared/format'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { ChevronRight } from '../shared/ui/icons'
import { ExportLink } from '../shared/ui/link'
import { SheetPicker } from '../shared/ui/file-controls'
import { Field, SearchField, Select, TextInput } from '../shared/ui/form'
import { newOperationId } from '../shared/operation-id'

// Points: the cross-student surfaces. Balances answer "who holds what",
// Movement answers "where did points move, for anyone", and Presets are the
// named corrections staff apply in one tap. The per-student ledger stays on
// the student page; this page never duplicates it.
export function PointsRoute() {
  const { search, hash } = useLocation()
  const active = hash === '#movement' || hash === '#presets' ? hash : '#balances'
  return (
    <section>
      <h1 className="text-xl">Points</h1>
      <nav aria-label="Points sections" className="staff-jumps">
        {Object.entries({'#balances': 'Balances', '#movement': 'Movement', '#presets': 'Adjustment presets'}).map(([target, label]) =>
          <Link key={target} to={{search, hash: target}} preventScrollReset
            aria-current={active === target ? 'page' : undefined}>{label}</Link>
        )}
      </nav>
      {active === '#movement' ? <Movement /> : active === '#presets' ? <Presets /> : <Balances />}
    </section>
  )
}

function Balances() {
  const { linkState } = useListContext()
  const [q, setQ] = useFilter('balanceQuery')
  const [size, setSize] = useFilter<string>('balanceLimit', '100')
  // offcut: the API returns a prefix, capped at 10,000. Use a cursor if larger cohorts need browsing.
  const limit = /^[1-9]\d{0,2}00$/.test(size) ? Math.min(Number(size), 10000) : 100
  const balances = useQuery({
    queryKey: [...qk.balances(q), limit],
    queryFn: () => listBalances(q, Math.min(limit + 1, 10000)),
    placeholderData: keepPreviousData,
  })

  const balancesExportHref = '/api/v1/points/balances.csv' + (q ? '?q=' + encodeURIComponent(q) : '')

  return (
    <div className="mt-6">
      <div className="flex flex-wrap items-baseline gap-3">
        <h2 className="text-md font-semibold text-ink">Balances</h2>
        <div className="flex-1" />
        <ExportLink href={balancesExportHref}>Export CSV</ExportLink>
      </div>
      <div className="mt-4 max-w-sm">
        <SearchField label="Search students" visibleLabel value={q} onQueryChange={value => setQ(value, ['balanceLimit'])} placeholder="W-code, name or nickname" />
      </div>
      {balances.isPlaceholderData && <p role="status">Updating balances…</p>}
      {queryGate(balances, 'the balances') ?? (
        <ul inert={balances.isPlaceholderData || undefined} aria-busy={balances.isPlaceholderData} className="mt-4 border-t border-line">
          {(balances.data?.students ?? []).slice(0, limit).map((s) => (
            <li
              key={s.student_id}
              className="group relative flex items-baseline gap-3 border-b border-line py-2.5 transition-[color,background-color,border-color,opacity,transform] duration-140 hover:bg-subtle"
            >
              <div className="min-w-0 flex-1 break-words">
                <Link state={linkState}
                  to={`/students/${s.student_id}`}
                  className="text-base text-ink after:absolute after:inset-0 after:content-[''] group-hover:underline focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-tealdeep"
                >
                  {s.full_name}
                </Link>
                {s.nickname && <span className="block text-sub text-secondary sm:hidden">{s.nickname}</span>}
              </div>
              <span className="num whitespace-nowrap text-sub text-secondary">{s.wcode}</span>
              <span className="hidden min-w-0 truncate text-sub text-secondary sm:block">{s.nickname || '—'}</span>
              <span className="num w-20 text-right text-base text-ink">{s.balance}</span>
              <ChevronRight className="h-4 w-4 shrink-0 self-center text-muted" />
            </li>
          ))}
        </ul>
      )}
      {balances.data && balances.data.students.length > limit && (
        <Button className="mt-4" size="sm" variant="secondary" pending={balances.isFetching}
          pendingLabel="Loading…" onClick={() => setSize(String(limit + 100))}>Load more balances</Button>
      )}
      {balances.data?.students.length === 10000 && <p role="status">Showing up to 10,000 matches. Search by W-code to find another student.</p>}
      {balances.data && balances.data.students.length === 0 ? (
        <p className="mt-4 text-base text-ink">No students match.</p>
      ) : null}
    </div>
  )
}

function Movement() {
  const { linkState } = useListContext()
  const canListCampaigns = useQuery(meQuery).data?.permissions.includes('campaign') ?? false
  const [q, setQ] = useFilter('q')
  const [campaignID, setCampaignID] = useFilter('campaignID')
  const [courseID, setCourseID] = useFilter('courseID')
  const [from, setFrom] = useFilter('from')
  const [to, setTo] = useFilter('to')
  const [adjusted, setAdjusted] = useFilter<string>('adjusted', '', ['', 'true', 'false'])
  const { after, older, newer } = useCursorPages('movementPages')

  const campaigns = useQuery({
    queryKey: qk.campaigns(''),
    enabled: canListCampaigns,
    queryFn: () => listCampaignsForPoints(),
  })
  const courses = useQuery({
    queryKey: qk.courses(''),
    queryFn: () => listCoursesForPoints(),
  })

  const params = new URLSearchParams()
  if (q) params.set('q', q)
  if (campaignID) params.set('campaign_id', campaignID)
  if (courseID) params.set('course_id', courseID)
  if (from) params.set('from', from)
  if (to) params.set('to', to)
  if (adjusted) params.set('adjusted', adjusted)
  const exportHref = '/api/v1/points/movement.csv' + (params.size ? '?' + params.toString() : '')
  params.set('limit', '51')
  if (after !== undefined) params.set('after', String(after))
  const qs = params.toString()

  const movement = useQuery({
    queryKey: qk.movement(Object.fromEntries(params)),
    queryFn: () => listMovement(qs),
    placeholderData: keepPreviousData,
  })

  const entries = movement.data?.entries.slice(0,50) ?? []
  const last = entries.at(-1)

  return (
    <div className="mt-6">
      <div className="flex flex-wrap items-baseline gap-3">
        <h2 className="text-md font-semibold text-ink">Movement</h2>
        <p className="text-sub text-secondary">Every points change, newest first.</p>
        <div className="flex-1" />
        <ExportLink href={exportHref}>Export CSV</ExportLink>
      </div>

      {canListCampaigns && queryGate(campaigns, 'campaigns')}
      {queryGate(courses, 'courses')}
      {courses.data?.truncated && <p role="status">Course filter shows the first {courses.data.courses.length} of {courses.data.total} courses. Choose All courses and narrow by student or date to include other courses.</p>}
      <div className="mt-4 grid gap-4 sm:grid-cols-2 md:grid-cols-3">
        <div className={canListCampaigns || campaignID ? '' : 'sm:col-span-2'}>
          <SearchField
            label="Student"
            visibleLabel
            value={q}
            placeholder="W-code or name"
            onQueryChange={(value) => {
              setQ(value, ['movementPages'])
            }}
          />
        </div>
        {(canListCampaigns || campaignID) && <Field label="Campaign">
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={campaignID} onChange={(e) => { setCampaignID(e.target.value, ['movementPages']) }}>
              <option value="">All campaigns</option>
              {campaignID && !campaigns.data?.campaigns.some(c => String(c.campaign_id) === campaignID) && <option value={campaignID}>Selected campaign</option>}
              {(campaigns.data?.campaigns ?? []).map((c) => (
                <option key={c.campaign_id} value={c.campaign_id}>
                  {c.name}
                </option>
              ))}
            </Select>
          )}
        </Field>}
        <Field label="Course">
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={courseID} onChange={(e) => { setCourseID(e.target.value, ['movementPages']) }}>
              <option value="">All courses</option>
              {courseID && !courses.data?.courses.some(c => String(c.course_id) === courseID) && <option value={courseID}>Selected course</option>}
              {(courses.data?.courses ?? []).map((c) => (
                <option key={c.course_id} value={c.course_id}>
                  {c.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label="Adjusted only">
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={adjusted} onChange={(e) => { setAdjusted(e.target.value, ['movementPages']) }}>
              <option value="">All</option>
              <option value="true">Adjustments and corrections</option>
              <option value="false">Awards and spends only</option>
            </Select>
          )}
        </Field>
        <Field label="From">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={from} onChange={(e) => { setFrom(e.target.value, ['movementPages']) }} />
          )}
        </Field>
        <Field label="To">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={to} onChange={(e) => { setTo(e.target.value, ['movementPages']) }} />
          )}
        </Field>
      </div>

      {queryGate(movement, 'the movement') ?? (
        <>
          <ul className="mt-4 border-t border-line" inert={movement.isPlaceholderData || undefined} aria-busy={movement.isPlaceholderData}>
            {entries.map((e) => (
              <li key={e.entry_id} className="flex items-start gap-4 border-b border-line py-2.5">
                <div className="min-w-0 flex-1">
                  <p className="text-base text-ink">{e.description}</p>
                  <p className="mt-0.5 text-sub text-secondary">
                    <Link state={linkState} className="underline" to={`/students/${e.student_id}`}><span className="whitespace-nowrap font-mono">{e.wcode}</span> · {e.full_name}</Link>
                    {e.campaign_name ? ` · ${e.campaign_name}` : ''}
                    {e.course_name ? ` · ${e.course_name}` : ''}
                    {e.adjusted ? ' · Adjusted' : ''}
                    {' · '}
                    {formatDateTime(e.created_at)} · {e.actor_name || "System"}
                  </p>
                </div>
                <p className={['num w-16 shrink-0 text-right text-base', e.points > 0 ? 'text-ink' : 'text-secondary'].join(' ')}>
                  {e.points > 0 ? `+${e.points}` : e.points}
                </p>
              </li>
            ))}
          </ul>
          {movement.data && movement.data.entries.length === 0 ? (
            <p className="mt-6 text-base text-ink">No movement matches these filters.</p>
          ) : null}
          <div className="mt-4 flex gap-3">
            {after !== undefined ? (
              <Button variant="secondary" size="sm" disabled={movement.isFetching} onClick={newer}>
                Newer entries
              </Button>
            ) : null}
            {last && (movement.data?.entries.length ?? 0) > 50 ? (
              <Button variant="secondary" size="sm" disabled={movement.isFetching} onClick={() => older(last.entry_id)}>
                Older entries
              </Button>
            ) : null}
          </div>
        </>
      )}
    </div>
  )
}

function Presets() {
  const queryClient = useQueryClient()
  const [reason, setReason] = useState('')
  const [points, setPoints] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [confirming, setConfirming] = useState<number | null>(null)

  const presets = useQuery({
    queryKey: qk.presets(),
    queryFn: () => listPresets(),
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: qk.presets() })

  // A bulk adjustment moves balances and writes movement, so all three
  // surfaces refetch. The bare ['balances'] / ['movement'] prefixes match
  // every parameterised key under them (the qk prefix pattern), because
  // those keys carry the sections' current filters.
  const invalidateAfterBulk = () => {
    invalidate()
    void queryClient.invalidateQueries({ queryKey: ['balances'] })
    void queryClient.invalidateQueries({ queryKey: ['movement'] })
  }

  const create = useMutation({
    mutationFn: () => createPreset(reason, Number(points)),
    onSuccess: () => {
      snackbar.show('Adjustment preset saved.')
      setReason('')
      setPoints('')
      setError(null)
      invalidate()
    },
    onError: (err) => setError(problemDetail(err, 'That preset could not be saved.')),
  })

  const remove = useMutation({
    mutationFn: (id: number) => deletePreset(id),
    onSuccess: () => {
      snackbar.show('Adjustment preset deleted.')
      setConfirming(null)
      invalidate()
    },
    onError: err => setError(problemDetail(err, "Could not delete the preset. Try again.")),
  })

  return (
    <div className="mt-6">
      <h2 className="text-md font-semibold text-ink">Adjustment presets</h2>
      <p className="mt-1 text-sub text-secondary">
        Choose a preset on a student’s ledger to fill in the points and reason before confirming.
      </p>

      <form
        data-staff-dirty={Boolean(reason || points)}
        className="mt-4 grid max-w-xl gap-4 sm:grid-cols-[1fr_8rem_auto] sm:items-end"
        onSubmit={(e) => {
          e.preventDefault()
          setError(null)
          create.mutate()
        }}
      >
        <Field label="Reason">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} disabled={create.isPending} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Late attendance" />
          )}
        </Field>
        <Field label="Points">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} disabled={create.isPending} type="number" value={points} onChange={(e) => setPoints(e.target.value)} placeholder="-100" className="num" />
          )}
        </Field>
        <Button type="submit" size="sm" pending={create.isPending} pendingLabel="Saving" disabled={reason.trim().length < 3 || points === '' || Number(points) === 0}>
          Add preset
        </Button>
      </form>
      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}

      {queryGate(presets, 'the presets') ?? (
        <ul className="mt-4 border-t border-line">
          {(presets.data?.presets ?? []).map((p) => (
            <li key={p.preset_id} className="border-b border-line py-2.5">
              <div className="flex flex-wrap items-baseline gap-3">
                <span className="min-w-24 flex-1 break-words text-base text-ink">{p.reason}</span>
                <span className="num w-16 text-right text-base text-ink">
                  {p.points > 0 ? `+${p.points}` : p.points}
                </span>
                {confirming === p.preset_id ? (
                  <>
                    <Button variant="danger" size="xs" pending={remove.isPending} pendingLabel="Deleting…" onClick={() => remove.mutate(p.preset_id)}>
                      Confirm delete
                    </Button>
                    <Button variant="secondary" size="xs" disabled={remove.isPending} onClick={() => setConfirming(null)}>
                      Keep
                    </Button>
                  </>
                ) : (
                  <Button variant="dangerQuiet" size="xs" onClick={() => setConfirming(p.preset_id)}>
                    Delete
                  </Button>
                )}
              </div>
              <PresetBulkImport presetId={p.preset_id} presetReason={p.reason} points={p.points} onDone={invalidateAfterBulk} />
            </li>
          ))}
        </ul>
      )}
      {presets.data && presets.data.presets.length === 0 ? (
        <p className="mt-4 text-base text-ink">No presets yet.</p>
      ) : null}
    </div>
  )
}

// PresetBulkImport is one preset's spreadsheet door: the template a staff
// member fills with one W-code per row, and the upload that applies the
// preset to every code in it. The hidden input + secondary button pairing
// mirrors ImportButton (file-controls.tsx); the outcome stays inline under
// the row — applied count, skipped count and the first few skip reasons —
// because the staff member is deciding here whether to fix the file.
function PresetBulkImport({
  presetId,
  presetReason,
  points,
  onDone,
}: {
  presetId: number
  points: number
  presetReason: string
  onDone: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<BulkAdjustResult | null>(null)
  const [error, setError] = useState<string | null>(null)
  // S04: one operation id per intentional import of one file, persisted
  // in sessionStorage under presetId + file fingerprint
  // (server SHA-256 of the reviewed file). Refresh recovery: a lost response or a
  // page refresh mid-import keeps the id, so picking the same file again
  // resumes the same operation instead of deducting twice. A confirmed
  // success clears it, so the next intentional import is a new action.
  // Errors keep it. Storage failures (private mode, quota) fall back to
  // the in-memory ref, which still covers a same-page retry.
  const operationRef = useRef<{ key: string; id: string } | null>(null)

  function operationIdFor(key: string): string {
    try {
      const stored = window.sessionStorage.getItem(key)
      if (stored) {
        operationRef.current = { key, id: stored }
        return stored
      }
    } catch {
      // sessionStorage unavailable: fall through to the in-memory ref.
    }
    if (!operationRef.current || operationRef.current.key !== key) {
      const id = newOperationId()
      operationRef.current = { key, id }
      try {
        window.sessionStorage.setItem(key, id)
      } catch {
        // Keep the in-memory copy only.
      }
    }
    return operationRef.current.id
  }

  function clearOperation(key: string) {
    if (operationRef.current?.key === key) operationRef.current = null
    try {
      window.sessionStorage.removeItem(key)
    } catch {
      // Nothing persisted to clear.
    }
  }

  async function onFile(file: File, digest: string) {
    const key = `points-preset-import:${presetId}:${digest}`
    setBusy(true)
    setError(null)
    try {
      const res = await importStudentsForPreset(presetId, file, operationIdFor(key))
      // Confirmed success: the operation is done, so the next import of
      // even the same file is a new intentional action with a new id.
      clearOperation(key)
      setResult(res)
      onDone()
    } catch (err) {
      // Keep the persisted operation id: the outcome is unknown, and a
      // retry with the same file must resume rather than deduct twice.
      setResult(null)
      setError(problemDetail(err, 'Import outcome unknown. Check Movement before retrying this file.'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <ExportLink href="/api/v1/points/presets/import-template">Template</ExportLink>
        {busy ? <p role="status">Importing…</p> : <SheetPicker path={`/points/presets/${presetId}/adjustments/import`}
          label="Import students" inputLabel={'Import students file for ' + presetReason} apply={onFile}
          consequence={`Apply ${points} points per student for ${presetReason}.`} />}
      </div>
      {result ? (
        <p className="mt-2 text-sub text-secondary">
          {'Applied ' + result.applied + ' · Skipped ' + result.skipped.length}
          {result.skipped.map((s, index) => <span key={index} className="block num">{s.wcode} — {s.reason}</span>)}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="mt-2 text-sub text-red">
          {error}
        </p>
      ) : null}
    </>
  )
}

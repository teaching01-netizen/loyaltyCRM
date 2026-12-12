import { useRef, useState } from 'react'
import { Link } from 'react-router-dom'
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
import { Field, SearchField, Select, TextInput } from '../shared/ui/form'

// Points: the cross-student surfaces. Balances answer "who holds what",
// Movement answers "where did points move, for anyone", and Presets are the
// named corrections staff apply in one tap. The per-student ledger stays on
// the student page; this page never duplicates it.
export function PointsRoute() {
  return (
    <section>
      <h1 className="text-xl">Points</h1>
      <Balances />
      <Movement />
      <Presets />
    </section>
  )
}

function Balances() {
  const [q, setQ] = useState('')
  const balances = useQuery({
    queryKey: qk.balances(q),
    queryFn: () => listBalances(q || undefined),
    placeholderData: keepPreviousData,
  })

  const balancesExportHref = '/api/v1/points/balances.csv' + (q ? '?q=' + encodeURIComponent(q) : '')

  return (
    <div className="mt-8">
      <div className="flex flex-wrap items-baseline gap-3">
        <h2 className="text-md font-semibold text-ink">Balances</h2>
        <div className="flex-1" />
        <ExportLink href={balancesExportHref}>Export CSV</ExportLink>
      </div>
      <div className="mt-4 max-w-sm">
        <SearchField label="Search students" visibleLabel value={q} onQueryChange={setQ} placeholder="W-code, name or nickname" />
      </div>
      {queryGate(balances, 'the balances') ?? (
        <ul className="mt-4 border-t border-line">
          {(balances.data?.students ?? []).map((s) => (
            <li
              key={s.student_id}
              className="group relative flex items-baseline gap-3 border-b border-line py-2.5 transition-[color,background-color,border-color,opacity,transform] duration-140 hover:bg-subtle"
            >
              <Link
                to={`/students/${s.student_id}`}
                className="min-w-0 flex-1 truncate text-base text-ink after:absolute after:inset-0 after:content-[''] group-hover:underline focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-tealdeep"
              >
                {s.full_name}
              </Link>
              <span className="num text-sub text-secondary">{s.wcode}</span>
              <span className="min-w-0 truncate text-sub text-secondary">{s.nickname || '—'}</span>
              <span className="num w-20 text-right text-base text-ink">{s.balance}</span>
              <ChevronRight className="h-4 w-4 shrink-0 self-center text-muted" />
            </li>
          ))}
        </ul>
      )}
      {balances.data && balances.data.students.length === 0 ? (
        <p className="mt-4 text-base text-ink">No students match.</p>
      ) : null}
    </div>
  )
}

function Movement() {
  const [q, setQ] = useState('')
  const [campaignID, setCampaignID] = useState('')
  const [courseID, setCourseID] = useState('')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [adjusted, setAdjusted] = useState('')
  const [after, setAfter] = useState<number | undefined>(undefined)

  const campaigns = useQuery({
    queryKey: qk.campaigns(''),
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
  if (after !== undefined) params.set('after', String(after))
  const qs = params.toString()

  const movement = useQuery({
    queryKey: qk.movement(Object.fromEntries(params)),
    queryFn: () => listMovement(qs),
    placeholderData: keepPreviousData,
  })

  const exportHref = `/api/v1/points/movement.csv${qs ? `?${qs.replace(/after=\d+&?/, '')}` : ''}`

  return (
    <div className="mt-12">
      <div className="flex flex-wrap items-baseline gap-3">
        <h2 className="text-md font-semibold text-ink">Movement</h2>
        <p className="text-sub text-secondary">Every points change, newest first.</p>
        <div className="flex-1" />
        <ExportLink href={exportHref}>Export CSV</ExportLink>
      </div>

      <div className="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <SearchField
          label="Student"
          visibleLabel
          value={q}
          placeholder="W-code or name"
          onQueryChange={(value) => {
            setQ(value)
            setAfter(undefined)
          }}
        />
        <Field label="Campaign">
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={campaignID} onChange={(e) => { setCampaignID(e.target.value); setAfter(undefined) }}>
              <option value="">All campaigns</option>
              {(campaigns.data?.campaigns ?? []).map((c) => (
                <option key={c.campaign_id} value={c.campaign_id}>
                  {c.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label="Course">
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={courseID} onChange={(e) => { setCourseID(e.target.value); setAfter(undefined) }}>
              <option value="">All courses</option>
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
            <Select id={id} invalid={invalid} value={adjusted} onChange={(e) => { setAdjusted(e.target.value); setAfter(undefined) }}>
              <option value="">All</option>
              <option value="true">Adjustments and corrections</option>
              <option value="false">Awards and spends only</option>
            </Select>
          )}
        </Field>
        <Field label="From">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={from} onChange={(e) => { setFrom(e.target.value); setAfter(undefined) }} />
          )}
        </Field>
        <Field label="To">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={to} onChange={(e) => { setTo(e.target.value); setAfter(undefined) }} />
          )}
        </Field>
      </div>

      {queryGate(movement, 'the movement') ?? (
        <>
          <ul className="mt-4 border-t border-line">
            {(movement.data?.entries ?? []).map((e) => (
              <li key={e.entry_id} className="flex items-start gap-4 border-b border-line py-2.5">
                <div className="min-w-0 flex-1">
                  <p className="text-base text-ink">{e.description}</p>
                  <p className="mt-0.5 text-sub text-secondary">
                    {e.wcode} · {e.full_name}
                    {e.campaign_name ? ` · ${e.campaign_name}` : ''}
                    {e.course_name ? ` · ${e.course_name}` : ''}
                    {e.adjusted ? ' · Adjusted' : ''}
                    {' · '}
                    {formatDateTime(e.created_at)}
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
              <Button variant="secondary" size="sm" onClick={() => setAfter(undefined)}>
                Newest
              </Button>
            ) : null}
            {movement.data?.next_cursor !== undefined && (movement.data?.entries.length ?? 0) > 0 ? (
              <Button variant="secondary" size="sm" onClick={() => setAfter(movement.data?.next_cursor)}>
                Older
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
      setConfirming(null)
      invalidate()
    },
  })

  return (
    <div className="mt-12">
      <h2 className="text-md font-semibold text-ink">Adjustment presets</h2>
      <p className="mt-1 text-sub text-secondary">
        Named corrections staff apply in one tap on a student&apos;s ledger. Applying one still
        writes a normal adjustment entry with this reason.
      </p>

      <form
        className="mt-4 grid max-w-xl gap-4 sm:grid-cols-[1fr_8rem_auto] sm:items-end"
        onSubmit={(e) => {
          e.preventDefault()
          setError(null)
          create.mutate()
        }}
      >
        <Field label="Reason">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Bad behavior" />
          )}
        </Field>
        <Field label="Points">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="number" value={points} onChange={(e) => setPoints(e.target.value)} placeholder="-100" className="num" />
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
              <div className="flex items-baseline gap-3">
                <span className="min-w-0 flex-1 truncate text-base text-ink">{p.reason}</span>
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
              <PresetBulkImport presetId={p.preset_id} presetReason={p.reason} onDone={invalidateAfterBulk} />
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
  onDone,
}: {
  presetId: number
  presetReason: string
  onDone: () => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<BulkAdjustResult | null>(null)
  const [error, setError] = useState<string | null>(null)
  // S04: one operation id per intentional import of one file, persisted
  // in sessionStorage under presetId + file fingerprint
  // (name:size:lastModified). Refresh recovery: a lost response or a
  // page refresh mid-import keeps the id, so picking the same file again
  // resumes the same operation instead of deducting twice. A confirmed
  // success clears it, so the next intentional import is a new action.
  // Errors keep it. Storage failures (private mode, quota) fall back to
  // the in-memory ref, which still covers a same-page retry.
  const operationRef = useRef<{ key: string; id: string } | null>(null)

  function operationKeyFor(file: File): string {
    return `points-preset-import:${presetId}:${file.name}:${file.size}:${file.lastModified}`
  }

  function operationIdFor(file: File): string {
    const key = operationKeyFor(file)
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
      const id =
        typeof crypto !== 'undefined' && 'randomUUID' in crypto
          ? crypto.randomUUID()
          : 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {
              const r = (Math.random() * 16) | 0
              const v = c === 'x' ? r : (r & 0x3) | 0x8
              return v.toString(16)
            })
      operationRef.current = { key, id }
      try {
        window.sessionStorage.setItem(key, id)
      } catch {
        // Keep the in-memory copy only.
      }
    }
    return operationRef.current.id
  }

  function clearOperation(file: File) {
    const key = operationKeyFor(file)
    if (operationRef.current?.key === key) operationRef.current = null
    try {
      window.sessionStorage.removeItem(key)
    } catch {
      // Nothing persisted to clear.
    }
  }

  async function onFile(file: File | undefined) {
    if (!file) return
    setBusy(true)
    setError(null)
    try {
      const res = await importStudentsForPreset(presetId, file, operationIdFor(file))
      // Confirmed success: the operation is done, so the next import of
      // even the same file is a new intentional action with a new id.
      clearOperation(file)
      setResult(res)
      onDone()
    } catch (err) {
      // Keep the persisted operation id: the outcome is unknown, and a
      // retry with the same file must resume rather than deduct twice.
      setResult(null)
      setError(problemDetail(err, 'That import could not be applied.'))
    } finally {
      setBusy(false)
      if (inputRef.current) inputRef.current.value = ''
    }
  }

  return (
    <>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <ExportLink href="/api/v1/points/presets/import-template">Template</ExportLink>
        <input
          ref={inputRef}
          type="file"
          accept=".xlsx"
          className="hidden"
          aria-label={'Import students file for ' + presetReason}
          onChange={(e) => void onFile(e.target.files?.[0])}
        />
        <Button variant="secondary" size="sm" pending={busy} pendingLabel="Importing…" onClick={() => inputRef.current?.click()}>
          Import students
        </Button>
      </div>
      {result ? (
        <p className="mt-2 text-sub text-secondary">
          {'Applied ' + result.applied + ' · Skipped ' + result.skipped.length}
          {result.skipped.length > 0 ? ': ' + result.skipped.slice(0, 5).map((s) => s.wcode + ' — ' + s.reason).join('; ') + (result.skipped.length > 5 ? ' …' : '') : ''}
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

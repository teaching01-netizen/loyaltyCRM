import { LocalList, pageSize } from '../shared/ui/pagination'
import { snackbar } from '../shared/snackbar'
import { useDiscard } from '../shared/ui/dialog'
import { ConfirmDialog } from '../shared/ui/form'
import { useFilter, useListContext } from '../shared/use-filter'
import { useEffect, useState } from 'react'
import { Link, useLocation, useParams } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { getStudentLedger } from '../shared/api/ops/ledger'
import { newOperationId } from '../shared/operation-id'
import { adjustStudent, listPresets } from '../shared/api/ops/points'
import { qk } from '../shared/api/keys'
import type { LedgerEntry } from '../shared/api/types'
import { formatDateTime, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { Segmented } from '../shared/ui/segmented'
import { BackLink, ExportLink } from '../shared/ui/link'

// The ledger. One student, one month, one list: every movement carries its
// origin, because three award paths writing one ledger is the whole design.
export function LedgerRoute() {
  const { source } = useListContext()
  const back = source ?? '/points'
  const label = back.startsWith('/admin/students') ? 'Students' : back.startsWith('/rooms/') ? (back.includes('/absences') ? 'Absences' : 'Class roster') :
    back.startsWith('/admin/courses/') ? 'Enrolment' : 'Points'
  const studentId = useParams().studentId ?? ''
  const location = useLocation()
  const [month, setMonth] = useFilter('month')
  const queryClient = useQueryClient()
  const [adjusting, setAdjusting] = useState<Awaited<ReturnType<typeof getStudentLedger>> | null>(null)

  const ledger = useQuery({
    queryKey: qk.ledger(studentId, month),
    queryFn: () => getStudentLedger(studentId, month),
    placeholderData: keepPreviousData,
    enabled: studentId.length > 0,
  })

  useEffect(() => {
    if (ledger.isPlaceholderData || ledger.data?.student_id !== studentId ||
        !/^#entry-\d+$/.test(location.hash)) return
    const target = document.getElementById(location.hash.slice(1))
    target?.focus({ preventScroll: true })
    target?.scrollIntoView?.({ block: 'center' })
  }, [location.key, location.hash, ledger.data, ledger.isPlaceholderData, studentId])

  if (!studentId) {
    return <p className="text-base text-ink">That student address is not valid.</p>
  }

  // Keep the editor's identity on month fetch failure, without displaying stale entries.
  const data = ledger.data ?? (adjusting?.student_id === studentId ? adjusting : null)
  if (!data) {
    return queryGate(ledger, 'the ledger', { pending: <LedgerSkeleton /> })
  }

  const monthNames = data.months.includes(data.month) ? data.months : [...data.months, data.month]
  const visibleIds = new Set(data.entries.map(entry => entry.entry_id))
  const oldest = data.entries.at(-1)
  // S01: placeholder data from another student is never this student's
  // identity. While the route id and the loaded record disagree (slow or
  // failed read after navigation), exports and adjustment submits stay
  // blocked, and the adjustment form remounts keyed by student so a draft
  // typed for one student can never be submitted to another.
  const identityResolved = data.student_id === studentId

  // S01: while identity is unresolved (placeholder data still belongs to
  // the previous student), never render that student's header, month
  // pills or adjustment form as if they were this student's. A skeleton
  // stands in until the route's own record lands.
  if (!identityResolved) {
    return (
      <section>
        <BackLink to={back}>Back to {label}</BackLink>
        <p className="mt-4 text-sub text-secondary" role="status">
          Loading…
        </p>
        <div className="mt-4">
          <LedgerSkeleton />
        </div>
      </section>
    )
  }

  return (
    <section>
      <BackLink to={back}>Back to {label}</BackLink>

      <div className="mt-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <span>Ledger</span><h1 className="text-xl">{data.full_name}</h1>
        <p className="num text-sub text-secondary">{data.wcode}</p>
        <div className="flex-1" />
        <p className="text-sub text-secondary">
          <span className="num text-ink">{data.balance}</span> points
        </p>
        {identityResolved && ledger.data && !ledger.isPlaceholderData ? (
          <ExportLink href={`/api/v1/students/${studentId}/ledger.csv?month=${data.month}`}>
            Export CSV
          </ExportLink>
        ) : null}
      </div>

      <div className="mt-6 flex flex-wrap items-center gap-3">
        <Segmented
          label="Month"
          value={month || data.month}
          options={monthNames.map((m) => ({ value: m, label: monthLabel(m) }))}
          onChange={(next) => {
            // Already-displayed month (data.month while month state is ''): no new key, no refetch.
            if (next === (month || ledger.data?.month)) {
              return
            }
            setMonth(next)
          }}
        />

        <div className="flex-1" />

        <Button variant="secondary" size="sm" disabled={!identityResolved} onClick={() => setAdjusting(data)}>
          Adjust
        </Button>
      </div>

      {adjusting ? (
        <AdjustForm
          key={studentId}
          recipient={data.full_name} wcode={data.wcode}
          studentId={studentId}
          blocked={!identityResolved || !ledger.data}
          onDone={(capturedStudentId) => {
            // S01: only the student the form was bound to may be closed
            // and invalidated. A completion arriving after navigation
            // belongs to the captured id, never the current route id.
            if (capturedStudentId !== studentId) {
              return
            }
            setAdjusting(null)
            void queryClient.invalidateQueries({queryKey:['balances']})
            void queryClient.invalidateQueries({queryKey:['movement']})
            void queryClient.invalidateQueries({ queryKey: qk.ledgerPrefix(capturedStudentId) })
            void queryClient.invalidateQueries({ queryKey: qk.studentsPrefix() })
          }}
        />
      ) : null}

      {ledger.isError && queryGate(ledger, 'the ledger')}
      {ledger.data && <>
      {oldest?.balance_after != null && <p>Opening balance {oldest.balance_after - oldest.points}</p>}
      {ledger.isPlaceholderData ? (
        <p className="mt-4 text-sub text-secondary" role="status">
          Loading {monthLabel(month || data.month)}…
        </p>
      ) : (
        <p className="mt-4 text-sub text-secondary">
          <span className="num text-ink">{data.total}</span> in this month,{' '}
          {data.entries.length} {plural(data.entries.length, 'movement')}
        </p>
      )}

      <div
        aria-busy={ledger.isPlaceholderData}
        className={ledger.isPlaceholderData ? 'opacity-50 transition-opacity' : 'transition-opacity'}
      >
        <LocalList rows={data.entries} label="Search ledger" placeholder="Description, course or staff name"
          text={row => `${row.description} ${row.course_name ?? ''} ${row.actor_name ?? ''} ${originLabel(row.origin)}`} key={studentId + data.month + location.hash}
          initialPage={1 + Math.floor(Math.max(0, data.entries.findIndex(entry => location.hash === '#entry-' + entry.entry_id)) / pageSize)}>{visible => (
          <ul className="mt-4 border-t border-line">
            {visible.map((entry) => (
              <LedgerRow linkOriginal={visibleIds.has(entry.corrects_entry_id ?? -1)} key={entry.entry_id} entry={entry} />
            ))}
          </ul>
        )}</LocalList>

        {data.entries.length === 0 && !ledger.isPlaceholderData ? (
          <p className="mt-6 text-base text-ink">No points yet this month.</p>
        ) : null}
      </div>
      </>}
    </section>
  )
}

// LedgerRow. The sign is the only difference the eye needs; the origin is a word
// so a correction never looks like an award at a glance.
function LedgerRow({ entry, linkOriginal }: { entry: LedgerEntry; linkOriginal: boolean }) {
  const location = useLocation()
  const original = new URLSearchParams(location.search)
  if (entry.corrects_month) original.set('month', entry.corrects_month)
  const positive = entry.points > 0

  return (
    <li tabIndex={-1} id={`entry-${entry.entry_id}`} className="scroll-mt-20 flex items-start gap-4 border-b border-line py-2.5">
      <div className="min-w-0 flex-1">
        <p className="text-base text-ink">{entry.description}</p>
        <p className="mt-0.5 text-sub text-secondary">
          {originLabel(entry.origin)}
          {entry.course_name ? ` · ${entry.course_name}` : ''}
          {' · '}
          {formatDateTime(entry.at)} · {entry.actor_name || 'System'}
          {entry.balance_after != null && ` · Balance ${entry.balance_after}`}
          {entry.corrects_entry_id && (linkOriginal || entry.corrects_month) ?
            <Link className="underline" state={location.state}
              to={{search: original.toString(), hash: '#entry-' + entry.corrects_entry_id}}>
              {' · corrects entry '}{entry.corrects_entry_id}
            </Link> : entry.corrects_entry_id ? ' · original entry unavailable' : ''}
        </p>
      </div>
      <p className={['num w-14 shrink-0 text-right text-base', positive ? 'text-ink' : 'text-secondary'].join(' ')}>
        {positive ? `+${entry.points}` : entry.points}
      </p>
    </li>
  )
}

function AdjustForm({ recipient, wcode, studentId, blocked, onDone }: { recipient: string; wcode: string; studentId: string; blocked: boolean; onDone: (targetStudentId: string) => void }) {
  // The submit target is bound at mount (the parent keys this form by
  // student, so a route change discards the draft instead of retargeting
  // it). blocked additionally refuses every submit while identity is
  // unresolved, however the form was reached.
  const discard = useDiscard()
  const [review, setReview] = useState(false)
  const targetStudentId = studentId
  const [points, setPoints] = useState('')
  const [reason, setReason] = useState('')
  const [presetID, setPresetID] = useState('')
  const [error, setError] = useState<string | null>(null)

  const presets = useQuery({
    queryKey: qk.presets(),
    queryFn: () => listPresets(),
  })
  const chosenPreset = (presets.data?.presets ?? []).find((p) => String(p.preset_id) === presetID)
  const usePreset = Boolean(
    chosenPreset && Number(points) === chosenPreset.points && reason === chosenPreset.reason,
  )

  const [operationId] = useState(newOperationId)
  const adjust = useMutation({
    mutationFn: () => adjustStudent(targetStudentId, operationId, usePreset && chosenPreset ? { preset_id: chosenPreset.preset_id } : { points: Number(points), reason }),
    onSuccess: () => {
      snackbar.show(`Points adjusted for ${wcode}.`)
      onDone(targetStudentId)
    },
    onError: (err) => {
      setError(problemDetail(err, 'Adjustment outcome unknown. Check the ledger before submitting again.'))
    },
  })

  return (
    <form
      data-staff-dirty={Boolean(points || reason)}
      className="mt-4 rounded-lg border border-line bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault()
        if (blocked) {
          return
        }
        setError(null)
        setReview(true)
      }}
    >
      {discard.dialog}
      <ConfirmDialog open={review} title={`Adjust points for ${recipient}?`}
        description={<><span className="num whitespace-nowrap">{wcode}</span> · Record {points} points for “{reason}”. This entry stays in the ledger.</>}
        confirmDisabled={blocked} confirmLabel="Record adjustment" variant="primary" onClose={() => setReview(false)}
        onConfirm={() => { setReview(false); adjust.mutate() }} />
      {queryGate(presets,'adjustment presets')}
      {(presets.data?.presets.length ?? 0) > 0 ? (
        <label className="mb-4 block max-w-sm">
          <span className="text-sub font-medium text-ink">Preset</span>
          <select
            disabled={adjust.isPending}
            value={presetID}
            onChange={(e) => {
              const id = e.target.value
              const preset = (presets.data?.presets ?? []).find((p) => String(p.preset_id) === id)
              discard.request(Boolean(preset && !usePreset && (points || reason)), () => {
                setPresetID(id)
                if (preset) {
                  setPoints(String(preset.points))
                  setReason(preset.reason)
                }
              })
            }}
            className="mt-1.5 h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          >
            <option value="">Type it yourself</option>
            {(presets.data?.presets ?? []).map((p) => (
              <option key={p.preset_id} value={p.preset_id}>
                {p.reason} ({p.points > 0 ? '+' + p.points : p.points})
              </option>
            ))}
          </select>
        </label>
      ) : null}
      <div className="grid gap-4 sm:grid-cols-[8rem_1fr]">
        <label className="block">
          <span className="text-sub font-medium text-ink">Points</span>
          <input
            type="number"
            disabled={adjust.isPending}
            value={points}
            onChange={(e) => setPoints(e.target.value)}
            placeholder="-100"
            className="num mt-1.5 h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          />
        </label>

        <label className="block">
          <span className="text-sub font-medium text-ink">Reason</span>
          <input
            disabled={adjust.isPending}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="Bad behavior"
            className="mt-1.5 h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          />
        </label>
      </div>

      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}

      <div className="mt-4 flex items-center gap-3">
        <Button
          type="submit"
          size="sm"
          pending={adjust.isPending}
          pendingLabel="Saving"
          disabled={blocked || !Number.isSafeInteger(Number(points)) || Number(points) === 0 || reason.trim().length < 3}
        >
          Save adjustment
        </Button>
        <Button variant="quiet" size="sm" disabled={adjust.isPending} onClick={() => discard.request(Boolean(points || reason), () => onDone(targetStudentId))}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function LedgerSkeleton() {
  return (
    <div aria-hidden="true" className="space-y-3">
      <div className="h-7 w-48 rounded-sm bg-subtle" />
      <div className="h-4 w-32 rounded-sm bg-subtle" />
      {[0, 1, 2, 3, 4].map((i) => (
        <div key={i} className="h-12 rounded-sm bg-subtle" />
      ))}
    </div>
  )
}

function originLabel(origin: LedgerEntry['origin']): string {
  switch (origin) {
    case 'class':
      return 'Class'
    case 'campaign':
      return 'Campaign'
    case 'adjustment':
      return 'Adjustment'
    case 'redemption':
      return 'Redeemed'
  }
}

function monthLabel(value: string): string {
  const [year, month] = value.split('-').map(Number)
  if (!year || !month) {
    return value
  }
  return new Date(year, month - 1, 1).toLocaleDateString('en-GB', { month: 'short', year: 'numeric' })
}

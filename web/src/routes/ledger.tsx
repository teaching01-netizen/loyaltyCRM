import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Ledger, LedgerEntry } from '../shared/api/types'
import { formatDate, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'

// The ledger. One student, one month, one list: every movement carries its
// origin, because three award paths writing one ledger is the whole design.
export function LedgerRoute() {
  const studentId = useParams().studentId ?? ''
  const [month, setMonth] = useState('')
  const queryClient = useQueryClient()
  const [adjusting, setAdjusting] = useState(false)

  const ledger = useQuery({
    queryKey: qk.ledger(studentId, month),
    queryFn: () => api<Ledger>(`/students/${studentId}/ledger${month ? `?month=${month}` : ''}`),
    enabled: studentId.length > 0,
  })

  if (!studentId) {
    return <p className="text-base text-ink">That student address is not valid.</p>
  }

  if (ledger.isPending || ledger.isError) {
    return queryGate(ledger, 'the ledger', { pending: <LedgerSkeleton /> })
  }

  const data = ledger.data
  const monthNames = data.months

  return (
    <section>
      <Link to="/admin/students" className="text-sub text-tealdeep">
        Students
      </Link>

      <div className="mt-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h1 className="text-xl">{data.full_name}</h1>
        <p className="num text-sub text-muted">{data.wcode}</p>
        <div className="flex-1" />
        <p className="text-sub text-muted">
          <span className="num text-ink">{data.balance}</span> points
        </p>
        <a
          href={`/api/v1/students/${studentId}/ledger.csv?month=${month}`}
          className="text-sub text-muted hover:text-ink"
        >
          Export CSV
        </a>
      </div>

      <div role="group" aria-label="Month" className="mt-6 flex flex-wrap items-center gap-1">
        {monthNames.map((m) => (
          <button
            key={m}
            type="button"
            aria-pressed={(month || data.month) === m}
            onClick={() => setMonth(m)}
            className={[
              'inline-flex h-8 items-center rounded-md px-3 text-sub transition-colors duration-140',
              (month || data.month) === m ? 'bg-tealsoft text-tealdeep' : 'text-muted hover:text-ink',
            ].join(' ')}
          >
            {monthLabel(m)}
          </button>
        ))}

        <div className="flex-1" />

        <button
          type="button"
          onClick={() => setAdjusting(true)}
          className="h-9 rounded-md border border-line px-3 text-sub font-medium text-ink"
        >
          Adjust
        </button>
      </div>

      {adjusting ? (
        <AdjustForm
          studentId={studentId}
          onDone={() => {
            setAdjusting(false)
            void queryClient.invalidateQueries({ queryKey: ['ledger', studentId] })
            void queryClient.invalidateQueries({ queryKey: ['students'] })
          }}
        />
      ) : null}

      <p className="mt-4 text-sub text-muted">
        <span className="num text-ink">{data.total}</span> in this month,{' '}
        {data.entries.length} {plural(data.entries.length, 'movement')}
      </p>

      <ul className="mt-4 border-t border-line">
        {data.entries.map((entry) => (
          <LedgerRow key={entry.entry_id} entry={entry} />
        ))}
      </ul>

      {data.entries.length === 0 ? (
        <p className="mt-6 text-base text-ink">No points yet this month.</p>
      ) : null}
    </section>
  )
}

// LedgerRow. The sign is the only difference the eye needs; the origin is a word
// so a correction never looks like an award at a glance.
function LedgerRow({ entry }: { entry: LedgerEntry }) {
  const positive = entry.points > 0

  return (
    <li className="flex items-start gap-4 border-b border-line py-2.5">
      <div className="min-w-0 flex-1">
        <p className="text-base text-ink">{entry.description}</p>
        <p className="mt-0.5 text-sub text-muted">
          {originLabel(entry.origin)}
          {entry.course_name ? ` · ${entry.course_name}` : ''}
          {' · '}
          {formatDateTime(entry.at)}
          {entry.corrects_entry_id ? ` · corrects entry ${entry.corrects_entry_id}` : ''}
        </p>
      </div>
      <p className={['num w-14 shrink-0 text-right text-base', positive ? 'text-ink' : 'text-muted'].join(' ')}>
        {positive ? `+${entry.points}` : entry.points}
      </p>
    </li>
  )
}

function AdjustForm({ studentId, onDone }: { studentId: string; onDone: () => void }) {
  const [points, setPoints] = useState('')
  const [reason, setReason] = useState('')
  const [error, setError] = useState<string | null>(null)

  const adjust = useMutation({
    mutationFn: () => post(`/students/${studentId}/adjustments`, { points: Number(points), reason }),
    onSuccess: onDone,
    onError: (err) => {
      setError(err instanceof ProblemError ? err.problem.detail : 'The adjustment failed. Try again.')
    },
  })

  return (
    <form
      className="mt-4 rounded-lg border border-line bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault()
        setError(null)
        adjust.mutate()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-[8rem_1fr]">
        <label className="block">
          <span className="text-sub font-medium text-ink">Points</span>
          <input
            type="number"
            value={points}
            onChange={(e) => setPoints(e.target.value)}
            placeholder="-100"
            className="num mt-1.5 h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
          />
        </label>

        <label className="block">
          <span className="text-sub font-medium text-ink">Reason</span>
          <input
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="Bad behavior"
            className="mt-1.5 h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
          />
        </label>
      </div>

      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}

      <div className="mt-4 flex items-center gap-3">
        <button
          type="submit"
          disabled={adjust.isPending || points === '' || reason.trim().length < 3}
          className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface disabled:opacity-60"
        >
          {adjust.isPending ? 'Saving' : 'Save adjustment'}
        </button>
        <button type="button" onClick={onDone} className="h-9 rounded-md px-3 text-sub text-muted">
          Cancel
        </button>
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

function formatDateTime(value: string): string {
  const date = new Date(value)
  return formatDate(`${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`)
}

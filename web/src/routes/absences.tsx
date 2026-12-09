import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, put, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Absence, AbsenceReport } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'

// The absence report. Warwick had no such screen; this one is the reason a
// teacher opens the app the morning after a class.
export function AbsencesRoute() {
  const sessionId = Number(useParams().sessionId)
  const queryClient = useQueryClient()
  const [noting, setNoting] = useState<Absence | null>(null)

  const report = useQuery({
    queryKey: qk.absences(sessionId),
    queryFn: () => api<AbsenceReport>(`/sessions/${sessionId}/absences`),
    enabled: Number.isFinite(sessionId),
  })

  if (!Number.isFinite(sessionId)) {
    return <p className="text-base text-ink">That class address is not valid.</p>
  }

  if (report.isPending || report.isError) {
    return queryGate(report, 'the report')
  }

  const data = report.data

  return (
    <section>
      <Link to={`/rooms/${sessionId}`} className="text-sub text-tealdeep">
        Back to the class
      </Link>

      <h1 className="mt-3 text-xl">Absences</h1>
      <p className="mt-1 text-sub text-muted">
        <span className="num text-ink">{data.checked_in}</span> of{' '}
        <span className="num text-ink">{data.enrolled}</span> checked in ·{' '}
        <span className="num text-ink">{Math.round(data.attendance_rate * 100)}%</span> attendance
      </p>

      <div className="mt-6 flex items-center gap-3">
        <a
          href={`/api/v1/sessions/${sessionId}/absences.csv`}
          className="h-9 rounded-md border border-line px-3 pt-1.5 text-sub font-medium text-ink"
        >
          Export CSV
        </a>
      </div>

      <ul className="mt-6 border-t border-line">
        {data.absent.map((student) => (
          <li key={student.student_id} className="flex items-start gap-3 border-b border-line py-3">
            <div className="min-w-0 flex-1">
              <p className="text-base text-ink">{student.full_name}</p>
              <p className="mt-0.5 text-sub text-muted">
                <span className="num">{student.wcode}</span>
                {student.school ? ` · ${student.school}` : ''}
              </p>
              {student.note ? (
                <p className="mt-1 text-sub text-body">
                  {student.note}
                  {student.note_by ? <span className="text-muted"> · {student.note_by}</span> : null}
                </p>
              ) : null}
            </div>

            <button type="button" onClick={() => setNoting(student)} className="shrink-0 text-sub text-tealdeep">
              {student.note ? 'Edit note' : 'Add note'}
            </button>

            <Link to={`/students/${student.student_id}`} className="shrink-0 text-sub text-muted">
              Ledger
            </Link>
          </li>
        ))}
      </ul>

      {data.absent.length === 0 ? (
        <p className="mt-8 text-base text-ink">Everyone is in. Nothing to follow up.</p>
      ) : null}

      {noting ? (
        <NoteSheet
          sessionId={sessionId}
          absence={noting}
          onDone={() => {
            setNoting(null)
            void queryClient.invalidateQueries({ queryKey: qk.absences(sessionId) })
          }}
        />
      ) : null}
    </section>
  )
}

function NoteSheet({
  sessionId,
  absence,
  onDone,
}: {
  sessionId: number
  absence: Absence
  onDone: () => void
}) {
  const [note, setNote] = useState(absence.note ?? '')
  const [error, setError] = useState<string | null>(null)

  const save = useMutation({
    mutationFn: () => put(`/sessions/${sessionId}/absences/${absence.student_id}`, { note }),
    onSuccess: onDone,
    onError: (err) => {
      setError(err instanceof ProblemError ? err.problem.detail : 'The note could not be saved. Try again.')
    },
  })

  return (
    <form
      className="mt-6 rounded-lg border border-line bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault()
        setError(null)
        save.mutate()
      }}
    >
      <h2 className="text-md font-semibold text-ink">{absence.full_name}</h2>
      <p className="mt-1 text-sub text-muted">
        An absence note is an annotation, not a check-in.
      </p>

      <label htmlFor="absence-note" className="mt-4 block text-sub font-medium text-ink">
        Note
      </label>
      <textarea
        id="absence-note"
        rows={3}
        value={note}
        onChange={(event) => setNote(event.target.value)}
        placeholder="Called in sick"
        className="mt-1.5 w-full rounded-md border border-line bg-surface p-3 text-base text-ink outline-none focus:border-tealdeep"
      />

      {error ? (
        <p role="alert" className="mt-2 text-sub text-red">
          {error}
        </p>
      ) : null}

      <div className="mt-4 flex items-center gap-3">
        <button
          type="submit"
          disabled={save.isPending || note.trim().length < 2}
          className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface disabled:opacity-60"
        >
          {save.isPending ? 'Saving' : 'Save note'}
        </button>
        <button type="button" onClick={onDone} className="h-9 rounded-md px-3 text-sub text-muted">
          Cancel
        </button>
      </div>
    </form>
  )
}

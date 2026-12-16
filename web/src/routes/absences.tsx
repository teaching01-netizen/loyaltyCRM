import { LocalList } from '../shared/ui/pagination'
import { snackbar } from '../shared/snackbar'
import { meQuery } from '../shared/api/ops/session'
import { useListContext } from '../shared/use-filter'
import { useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { getAbsences, saveAbsenceNote } from '../shared/api/ops/room'
import { qk } from '../shared/api/keys'
import type { Absence } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { BackLink, ExportLink, TextLink } from '../shared/ui/link'
import { BottomDialog, DialogClose } from '../shared/ui/dialog'

// The absence report. Warwick had no such screen; this one is the reason a
// teacher opens the app the morning after a class.
export function AbsencesRoute() {
  const {source,linkState} = useListContext()
  const canViewLedger = useQuery(meQuery).data?.permissions.includes('point') ?? false
  const sessionId = Number(useParams().sessionId)
  const queryClient = useQueryClient()
  const [noting, setNoting] = useState<Absence | null>(null)

  const report = useQuery({
    queryKey: qk.absences(sessionId),
    queryFn: () => getAbsences(sessionId),
    enabled: Number.isFinite(sessionId),
  })

  if (!Number.isFinite(sessionId)) {
    return (
      <section>
        <BackLink to="/courses">Back to courses</BackLink>
        <p className="mt-4 text-base text-ink">That class address is not valid.</p>
      </section>
    )
  }

  if (!report.data) {
    return queryGate(report, 'the report')
  }

  const data = report.data

  return (
    <section>
      <BackLink to={source ?? `/rooms/${sessionId}`}>Back to the class</BackLink>

      {report.isError && queryGate(report, 'the report')}
      <h1 className="mt-3 text-xl">Absences</h1>
      <p className="mt-1 text-sub text-secondary">
        <span className="num text-ink">{data.checked_in}</span> of{' '}
        <span className="num text-ink">{data.enrolled}</span> checked in ·{' '}
        <span className="num text-ink">{Math.round(data.attendance_rate * 100)}%</span> attendance
      </p>

      <div className="mt-6 flex items-center gap-3">
        <ExportLink href={`/api/v1/sessions/${sessionId}/absences.csv`}>Export CSV</ExportLink>
      </div>

      <LocalList rows={data.absent} label="Search absences" placeholder="Name, W-code or school"
        text={row => `${row.full_name} ${row.wcode} ${row.school ?? ''}`}>{visible => (
        <ul className="mt-6 border-t border-line">
          {visible.map((student) => (
            <li key={student.student_id} className="flex items-start gap-3 border-b border-line py-3">
              <div className="min-w-0 flex-1">
                <p className="text-base text-ink">{student.full_name}</p>
                <p className="mt-0.5 text-sub text-secondary">
                  <span className="num">{student.wcode}</span>
                  {student.school ? ` · ${student.school}` : ''}
                </p>
                {student.note ? (
                  <p className="mt-1 text-sub text-body">
                    {student.note}
                    {student.note_by ? <span className="text-secondary"> · {student.note_by}</span> : null}
                  </p>
                ) : null}
              </div>

              <Button variant="secondary" size="xs" className="shrink-0" onClick={() => setNoting(student)}>
                {student.note ? 'Edit note' : 'Add note'}
              </Button>

              {canViewLedger && <TextLink state={linkState} to={`/students/${student.student_id}`} className="shrink-0">
                Ledger
              </TextLink>}
            </li>
          ))}
        </ul>
      )}</LocalList>

      {data.absent.length === 0 ? (
        <p className="mt-8 text-base text-ink">Everyone is in. Nothing to follow up.</p>
      ) : null}

      {noting ? (
        <NoteSheet
          key={noting.student_id}
          sessionId={sessionId}
          absence={noting}
          onClose={() => setNoting(null)}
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
  onClose,
  onDone,
}: {
  sessionId: number
  absence: Absence
  onClose: () => void
  onDone: () => void
}) {
  const [note, setNote] = useState(absence.note ?? '')
  const [error, setError] = useState<string | null>(null)
  const noteRef = useRef<HTMLTextAreaElement>(null)

  const save = useMutation({
    mutationFn: () => saveAbsenceNote(sessionId, absence.student_id, note),
    onSuccess: () => {
      snackbar.show('Absence note saved.')
      onDone()
    },
    onError: (err) => {
      setError(problemDetail(err, 'The note could not be saved. Try again.'))
    },
  })

  return (
    <BottomDialog
      dismissible={!save.isPending}
      open
      onOpenChange={(next) => {
        if (!next && !save.isPending) {
          onClose()
        }
      }}
      title={absence.full_name}
      description="An absence note is an annotation, not a check-in."
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        noteRef.current?.focus()
      }}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault()
          setError(null)
          save.mutate()
        }}
      >
        <label htmlFor="absence-note" className="mt-4 block text-sub font-medium text-ink">
          Note
        </label>
        <textarea
          ref={noteRef}
          id="absence-note"
          rows={3}
          disabled={save.isPending}
          value={note}
          onChange={(event) => setNote(event.target.value)}
          placeholder="Called in sick"
          className="mt-1.5 w-full rounded-md border border-line bg-surface p-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
        />
        <p className="mt-2 text-sub text-secondary">At least 2 characters.</p>

        {error ? (
          <p role="alert" className="mt-2 text-sub text-red">
            {error}
          </p>
        ) : null}

        <div className="mt-4 flex items-center gap-3">
          <Button
            type="submit"
            size="sm"
            pending={save.isPending}
            pendingLabel="Saving"
            disabled={note.trim().length < 2}
          >
            Save note
          </Button>
          <DialogClose asChild><Button variant="quiet" size="sm" disabled={save.isPending}>Cancel</Button></DialogClose>
        </div>
      </form>
    </BottomDialog>
  )
}

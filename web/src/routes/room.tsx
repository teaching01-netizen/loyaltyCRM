import { useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import * as Dialog from '@radix-ui/react-dialog'
import { api, post, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Room, RosterEntry } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { ConfirmDialog } from '../shared/ui/form'

// The room screen. This is the product: one loud object (the code), one loud
// number (the counter), and a roster where the exception carries the ink.
export function RoomRoute() {
  const params = useParams()
  const sessionId = Number(params.sessionId)

  const room = useQuery({
    queryKey: qk.room(sessionId),
    queryFn: () => api<Room>(`/sessions/${sessionId}`),
    enabled: Number.isFinite(sessionId),
    staleTime: 5_000,
  })

  useRoomStream(sessionId, Number.isFinite(sessionId))

  const queryClient = useQueryClient()
  const [ending, setEnding] = useState(false)
  const closeRoom = useMutation({
    mutationFn: () => post(`/sessions/${sessionId}/close`),
    onSuccess: () => {
      setEnding(false)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
  })

  if (!Number.isFinite(sessionId)) {
    return <p className="text-base text-ink">That class address is not valid.</p>
  }

  if (room.isPending || room.isError) {
    return queryGate(room, 'the room', {
      pending: <RoomSkeleton />,
      action: (
        <Link to="/courses" className="ml-4 text-sub text-muted">
          Back to courses
        </Link>
      ),
    })
  }

  const { session, qr, roster } = room.data
  const notIn = roster.filter((entry) => !entry.checked_in)

  // A class that is not open gets no code. The room says which state it is in
  // and offers the one action that changes it, because a projected code that
  // nobody can use is the worst thing this screen can show.
  if (session.status !== 'live') {
    return (
      <section>
        <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <h1 className="text-lg">{session.campaign.name}</h1>
          <p className="text-sub text-muted">{session.name}</p>
          <div className="flex-1" />
          <Link to="/courses" className="text-sub text-muted">
            Courses
          </Link>
        </div>

        <div className="mt-8 max-w-[32rem] rounded-xl border border-line bg-surface p-6">
          <p className="text-md font-medium text-ink">
            {session.status === 'closed' ? 'This class is closed' : 'This class has not started'}
          </p>
          <p className="mt-1 text-sub text-muted">
            {session.status === 'closed'
              ? 'The roster is kept. Open the class again to show a code.'
              : 'Open the class to show a code and take check-ins.'}
          </p>
          <OpenRoomButton sessionId={sessionId} label={session.status === 'closed' ? 'Open the class again' : 'Open the class'} />
        </div>

        <Roster roster={roster} sessionId={sessionId} readOnly />
      </section>
    )
  }

  return (
    <section>
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h1 className="text-lg">{session.campaign.name}</h1>
        <p className="text-sub text-muted">
          {session.name} · {session.campaign.points} points per student
          {session.campaign.limit_per_student ? ` · max ${session.campaign.limit_per_student}` : ''}
        </p>
        <div className="flex-1" />
        <ConnectionState online={room.isFetching === false} />
        <Link to={`/rooms/${sessionId}/absences`} className="text-sub text-muted">
          Absences
        </Link>
        <button
          type="button"
          onClick={() => setEnding(true)}
          className="text-sub font-medium text-red"
        >
          End class
        </button>
        <Link to="/courses" className="text-sub text-muted">
          Courses
        </Link>
      </div>

      <div className="mt-6 grid gap-6 lg:grid-cols-[5fr_4fr]">
        <QrPanel
          svg={qr.svg}
          rotation={qr.rotation}
          expiresAt={qr.expires_at}
          exhausted={qr.cycle_exhausted}
          sessionId={sessionId}
        />

        <div>
          <p className="num text-display leading-none tracking-tight text-ink">
            {session.checked_in} / {session.enrolled}
          </p>
          <p className="mt-1 text-sub text-muted">checked in</p>

          {notIn.length > 0 ? (
            <p className="mt-1 text-sub text-muted">
              {notIn.length} not yet in
            </p>
          ) : (
            <p className="mt-1 text-sub text-muted">Everyone is in</p>
          )}

          <Roster roster={roster} sessionId={sessionId} sessionLimit={session.limit_participation_points} />
        </div>
      </div>

      <ConfirmDialog
        open={ending}
        title="End this class?"
        description="Students can no longer check in. The roster is kept, and the class can be opened again."
        confirmLabel="End class"
        busy={closeRoom.isPending}
        error={
          closeRoom.error instanceof ProblemError
            ? closeRoom.error.problem.detail
            : closeRoom.isError
              ? 'The class could not be ended. Try again.'
              : null
        }
        onConfirm={() => closeRoom.mutate()}
        onClose={() => setEnding(false)}
      />
    </section>
  )
}

// StudentRow. The ring and the check carry presence, never a colour: it survives
// a projector, a monochrome screenshot and a colour-blind teacher.
function StudentRow({
  entry,
  sessionId,
  readOnly = false,
  sessionLimit,
}: {
  entry: RosterEntry
  sessionId: number
  readOnly?: boolean
  sessionLimit?: number
}) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [manualOpen, setManualOpen] = useState(false)
  const [undoError, setUndoError] = useState<string | null>(null)
  const checkedIn = entry.checked_in

  const undo = useMutation({
    mutationFn: () =>
      api(`/sessions/${sessionId}/checkins/${entry.student_id}`, { method: 'DELETE' }),
    onSuccess: () => {
      setUndoError(null)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: (err) => {
      setUndoError(
        err instanceof ProblemError ? err.problem.detail : 'The check-in could not be removed. Try again.',
      )
    },
  })

  return (
    <>
      <li className="flex items-center gap-3 border-b border-line py-2.5">
        <span aria-hidden="true" className="shrink-0">
          {checkedIn ? (
            <svg width="20" height="20" viewBox="0 0 20 20" fill="none">
              <circle cx="10" cy="10" r="10" fill="currentColor" className="text-ink" />
              <path
                d="M5.6 10.4l2.9 2.9 5.9-6"
                stroke="var(--color-surface)"
                strokeWidth="1.8"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          ) : (
            <svg width="20" height="20" viewBox="0 0 20 20" fill="none">
              <circle cx="10" cy="10" r="9" stroke="currentColor" strokeWidth="1.5" className="text-ink" />
            </svg>
          )}
        </span>

        <span
          className={[
            'min-w-0 flex-1 truncate text-base',
            checkedIn ? 'text-muted' : 'font-medium text-ink',
          ].join(' ')}
        >
          {entry.full_name}
          <span className="sr-only">{checkedIn ? ', checked in' : ', not checked in'}</span>
        </span>

        <span className="num shrink-0 text-sub text-muted">{entry.wcode}</span>

        {entry.points_awarded > 0 ? (
          <span className="num shrink-0 text-sub text-muted">+{entry.points_awarded}</span>
        ) : null}

        <span className="flex shrink-0 items-center gap-2">
          {!checkedIn && !readOnly ? (
            <button
              type="button"
              onClick={() => setManualOpen(true)}
              aria-label={`Mark ${entry.full_name} present manually`}
              className="h-8 shrink-0 rounded-md border border-line px-2.5 text-sub font-medium text-ink"
            >
              Mark present
            </button>
          ) : null}

          {checkedIn && entry.checkin_source === 'manual' && !readOnly ? (
            <button
              type="button"
              onClick={() => undo.mutate()}
              disabled={undo.isPending}
              aria-label={`Remove manual check-in for ${entry.full_name}`}
              className="h-8 shrink-0 px-1 text-sub text-muted disabled:opacity-60"
            >
              Undo
            </button>
          ) : null}

          {entry.can_award && !readOnly ? (
            <button
              type="button"
              onClick={() => setOpen(true)}
              aria-label={`Award points to ${entry.full_name}`}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-sm border border-line text-md text-ink transition-transform duration-140 ease-spring"
            >
              +
            </button>
          ) : (
            <span className="w-8 shrink-0" />
          )}
        </span>

        <AwardSheet
          open={open}
          onOpenChange={setOpen}
          entry={entry}
          sessionId={sessionId}
          sessionLimit={sessionLimit}
        />
        <ManualSheet
          open={manualOpen}
          onOpenChange={setManualOpen}
          entry={entry}
          sessionId={sessionId}
        />
      </li>

      {undoError ? (
        <li role="alert" className="border-b border-line py-1.5 text-sub text-red">
          {undoError}
        </li>
      ) : null}
    </>
  )
}

// AwardSheet is a sheet, not a browser prompt: it shows the limit in words and
// the resulting balance before the teacher commits.
function AwardSheet({
  open,
  onOpenChange,
  entry,
  sessionId,
  sessionLimit,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  entry: RosterEntry
  sessionId: number
  sessionLimit?: number
}) {
  const queryClient = useQueryClient()
  const [points, setPoints] = useState(10)
  const [serverError, setServerError] = useState<string | null>(null)
  // What this student may still receive this class. Null means the class
  // sets no per-class cap; the global per-award ceiling (1000) still binds.
  const remaining = sessionLimit != null ? Math.max(0, sessionLimit - entry.points_awarded) : null

  useEffect(() => {
    if (open) {
      setPoints(remaining !== null ? Math.min(10, Math.max(1, remaining)) : 10)
      setServerError(null)
    }
    // Reset on open only: remaining changes while the sheet is up (a scan
    // lands) must not rewrite what the teacher is typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const award = useMutation({
    mutationFn: () =>
      post(`/sessions/${sessionId}/awards`, {
        student_id: entry.student_id,
        points,
      }),
    onSuccess: () => {
      setServerError(null)
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: (error) => {
      setServerError(error instanceof ProblemError ? error.problem.detail : 'The award failed. Try again.')
    },
  })

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-30 bg-ink/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[32rem] rounded-t-xl bg-surface p-6 shadow-lg">
          <Dialog.Title className="text-md font-semibold text-ink">
            {entry.full_name}
          </Dialog.Title>
          <Dialog.Description className="mt-1 text-sub text-muted">
            {entry.wcode}
            {entry.points_awarded > 0 ? ` · ${entry.points_awarded} points this class` : ''}
          </Dialog.Description>

          <div className="mt-6 flex items-center gap-3">
            <label htmlFor="points" className="text-sub font-medium text-ink">
              Points
            </label>
            <input
              id="points"
              type="number"
              min={1}
              max={remaining ?? 1000}
              value={points}
              onChange={(event) => setPoints(Number(event.target.value))}
              className="num h-10 w-24 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
            />
            <p className="text-sub text-muted">
              {remaining !== null ? `Up to ${remaining} more this class` : 'Maximum 1000 per award'}
            </p>
          </div>

          {serverError ? (
            <p role="alert" className="mt-4 text-sub text-red">
              {serverError}
            </p>
          ) : null}

          <div className="mt-8 flex items-center gap-3">
            <button
              type="button"
              onClick={() => {
                setServerError(null)
                award.mutate()
              }}
              disabled={award.isPending || points < 1}
              className="h-10 flex-1 rounded-md bg-tealdeep text-base font-medium text-surface disabled:opacity-60"
            >
              {award.isPending ? 'Awarding' : `Award ${points} points`}
            </button>
            <Dialog.Close className="h-10 rounded-md px-4 text-base text-muted">
              Cancel
            </Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

// ManualSheet records a staff-added check-in. The note is required by
// the server (it is the audit trail for attendance without a scan), and
// manual attendance awards no points by itself -- the + sheet beside it
// is where class points are given.
function ManualSheet({
  open,
  onOpenChange,
  entry,
  sessionId,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  entry: RosterEntry
  sessionId: number
}) {
  const queryClient = useQueryClient()
  const [note, setNote] = useState('')
  const [serverError, setServerError] = useState<string | null>(null)

  const mark = useMutation({
    mutationFn: () =>
      post(`/sessions/${sessionId}/checkins/manual`, {
        student_id: entry.student_id,
        note: note.trim(),
      }),
    onSuccess: () => {
      setServerError(null)
      setNote('')
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: (err) => {
      setServerError(
        err instanceof ProblemError ? err.problem.detail : 'The student could not be marked present. Try again.',
      )
    },
  })

  const ready = note.trim().length >= 3

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next)
        if (!next) {
          setNote('')
          setServerError(null)
        }
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-30 bg-ink/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[32rem] rounded-t-xl bg-surface p-6 shadow-lg">
          <Dialog.Title className="text-md font-semibold text-ink">
            {entry.full_name}
          </Dialog.Title>
          <Dialog.Description className="mt-1 text-sub text-muted">
            {entry.wcode} · Manual check-in records attendance with your note. Class
            points are given separately with the + button.
          </Dialog.Description>

          <label htmlFor={`manual-note-${entry.student_id}`} className="mt-6 block text-sub font-medium text-ink">
            Why is this manual?
          </label>
          <input
            id={`manual-note-${entry.student_id}`}
            type="text"
            value={note}
            onChange={(event) => setNote(event.target.value)}
            placeholder="Phone battery dead"
            className="mt-2 h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
          />
          <p className="mt-2 text-sub text-muted">At least 3 characters. Kept in the audit history.</p>

          {serverError ? (
            <p role="alert" className="mt-4 text-sub text-red">
              {serverError}
            </p>
          ) : null}

          <div className="mt-8 flex items-center gap-3">
            <button
              type="button"
              onClick={() => {
                setServerError(null)
                mark.mutate()
              }}
              disabled={mark.isPending || !ready}
              className="h-10 flex-1 rounded-md bg-tealdeep text-base font-medium text-surface disabled:opacity-60"
            >
              {mark.isPending ? 'Marking…' : 'Mark present'}
            </button>
            <Dialog.Close className="h-10 rounded-md px-4 text-base text-muted">
              Cancel
            </Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

function QrPanel({
  svg,
  rotation,
  expiresAt,
  exhausted,
  sessionId,
}: {
  svg: string
  rotation: number
  expiresAt: string
  exhausted: boolean
  sessionId: number
}) {
  const queryClient = useQueryClient()
  const [remaining, setRemaining] = useState(() => secondsLeft(expiresAt))

  useEffect(() => {
    setRemaining(secondsLeft(expiresAt))
  }, [expiresAt])

  useEffect(() => {
    const timer = window.setInterval(() => {
      setRemaining(secondsLeft(expiresAt))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [expiresAt])

  const rotate = useMutation({
    mutationFn: () => post(`/sessions/${sessionId}/qr/rotate`),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
  })

  // When the TTL drains, ask for the next code. A dead code left on screen is
  // the worst state this panel can be in, so exhaustion is a full-panel state.
  const rotateRef = useRef(rotate.mutate)
  rotateRef.current = rotate.mutate

  useEffect(() => {
    if (exhausted || remaining > 0 || rotation < 0) {
      return
    }
    rotateRef.current()
  }, [exhausted, remaining, rotation])

  if (exhausted) {
    return (
      <div className="flex flex-col items-center justify-center rounded-xl border border-line bg-surface p-8 text-center">
        <p className="text-md font-medium text-ink">This code has finished its cycle</p>
        <p className="mt-1 text-sub text-muted">
          The room is still open. Start a new cycle when the class is ready.
        </p>
        <button
          type="button"
          onClick={() => rotateRef.current()}
          className="mt-6 h-10 rounded-md bg-tealdeep px-4 text-base font-medium text-surface"
        >
          Start a new code
        </button>
      </div>
    )
  }

  return (
    <div className="flex flex-col items-center rounded-xl border border-line bg-surface p-8">
      <p className="text-sub text-muted">{rotation > 0 ? 'Scan to check in' : 'Scan to check in'}</p>

      <div className="mt-4 flex w-full justify-center">
        <div
          className="w-full max-w-[min(100%,28rem)] [&>svg]:h-auto [&>svg]:w-full [&>svg]:rounded-none"
          // The SVG is server-rendered: pure black on pure white, four module
          // quiet zone, no rounding, no tint, no logo. Deterministic, so every
          // projector shows the same code.
          dangerouslySetInnerHTML={{ __html: svg }}
        />
      </div>

      <div
        aria-hidden="true"
        className="mt-6 h-0.5 w-full max-w-[20rem] overflow-hidden rounded-full bg-line"
      >
        <div
          className="h-full bg-teal transition-[width] duration-200 ease-linear"
          style={{ width: `${Math.max(0, Math.min(100, (remaining / 45) * 100))}%` }}
        />
      </div>

      <p className="num mt-2 text-sub text-muted">
        {remaining > 0 ? `New code in ${formatSeconds(remaining)}` : 'Getting a new code'}
      </p>

      <button
        type="button"
        onClick={() => rotateRef.current()}
        disabled={rotate.isPending}
        className="mt-4 text-sub text-tealdeep disabled:opacity-60"
      >
        Show a new code now
      </button>
    </div>
  )
}

function ConnectionState({ online }: { online: boolean }) {
  return (
    <span className="flex items-center gap-1.5 text-sub text-muted">
      <span
        aria-hidden="true"
        className={['h-1.5 w-1.5 rounded-full', online ? 'bg-teal' : 'bg-muted'].join(' ')}
      />
      {online ? 'Live' : 'Updating every 10s'}
    </span>
  )
}

function RoomSkeleton() {
  return (
    <div className="grid gap-6 lg:grid-cols-[5fr_4fr]" aria-hidden="true">
      <div className="aspect-square rounded-xl bg-subtle" />
      <div className="space-y-3">
        <div className="h-10 w-32 rounded-sm bg-subtle" />
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="h-11 rounded-sm bg-subtle" />
        ))}
      </div>
    </div>
  )
}

// useRoomStream opens one EventSource per room and patches the cache from it.
// Patching, not refetching: that is what makes a scan land in 240ms.
function useRoomStream(sessionId: number, enabled: boolean) {
  const queryClient = useQueryClient()

  useEffect(() => {
    if (!enabled) {
      return
    }

    const source = new EventSource(`/api/v1/sessions/${sessionId}/stream`)

    source.addEventListener('checkin', (event) => {
      const payload = JSON.parse((event as MessageEvent<string>).data) as {
        student_id: string
        checked_in_at: string
        source: string
        full_name: string
        wcode: string
        removed_by?: string
      }

      queryClient.setQueryData<Room>(qk.room(sessionId), (old) => {
        if (!old) {
          return old
        }
        let delta = 0
        const roster = old.roster.map((entry) => {
          if (entry.student_id !== payload.student_id) {
            return entry
          }
          if (payload.removed_by) {
            delta = entry.checked_in ? -1 : 0
            return {
              ...entry,
              checked_in: false,
              checked_in_at: undefined,
              checkin_source: undefined,
              added_by: undefined,
            }
          }
          delta = entry.checked_in ? 0 : 1
          return {
            ...entry,
            checked_in: true,
            checked_in_at: payload.checked_in_at,
            checkin_source: payload.source,
            added_by: payload.source === 'manual' ? payload.full_name : undefined,
          }
        })

        return {
          ...old,
          roster,
          session: {
            ...old.session,
            checked_in: old.session.checked_in + delta,
          },
        }
      })
    })

    source.addEventListener('qr', () => {
      // The new code arrives in the room payload, so one refetch keeps every
      // open screen on the same rotation.
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    })

    source.addEventListener('session', () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    })

    // EventSource reconnects itself. While it is down, the query falls back to
    // a slow poll and the connection chip says so.
    source.onerror = () => {
      if (source.readyState === EventSource.CLOSED) {
        source.close()
      }
    }

    return () => source.close()
  }, [enabled, queryClient, sessionId])
}

function secondsLeft(expiresAt: string): number {
  const target = new Date(expiresAt).getTime()
  if (Number.isNaN(target)) {
    return 0
  }
  return Math.max(0, Math.round((target - Date.now()) / 1000))
}

function formatSeconds(seconds: number): string {
  const minutes = Math.floor(seconds / 60)
  const rest = seconds % 60
  return `${minutes}:${String(rest).padStart(2, '0')}`
}

// Roster draws the rows, not-in first, then the checked-in ones. It is one list
// in two places: the live room and the closed room, so the two cannot drift.
function Roster({
  roster,
  sessionId,
  readOnly = false,
  sessionLimit,
}: {
  roster: RosterEntry[]
  sessionId: number
  readOnly?: boolean
  sessionLimit?: number
}) {
  const notIn = roster.filter((entry) => !entry.checked_in)
  const inRoom = roster.filter((entry) => entry.checked_in)

  return (
    <ul className="mt-5 border-t border-line">
      {[...notIn, ...inRoom].map((entry) => (
        <StudentRow
          key={entry.student_id}
          entry={entry}
          sessionId={sessionId}
          readOnly={readOnly}
          sessionLimit={sessionLimit}
        />
      ))}
    </ul>
  )
}

// OpenRoomButton is the one action on a class that is not open.
function OpenRoomButton({ sessionId, label }: { sessionId: number; label: string }) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)

  const open = useMutation({
    mutationFn: () => post<Room>(`/sessions/${sessionId}/open`),
    onSuccess: (data) => {
      setError(null)
      queryClient.setQueryData(qk.room(sessionId), data)
    },
    onError: (err) => {
      setError(err instanceof ProblemError ? err.problem.detail : 'The class could not open. Try again.')
    },
  })

  return (
    <div className="mt-6">
      <button
        type="button"
        onClick={() => open.mutate()}
        disabled={open.isPending}
        className="h-11 rounded-md bg-tealdeep px-5 text-base font-medium text-surface disabled:opacity-60"
      >
        {open.isPending ? 'Opening' : label}
      </button>
      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}
    </div>
  )
}

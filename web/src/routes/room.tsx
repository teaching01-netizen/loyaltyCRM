import { useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import * as Dialog from '@radix-ui/react-dialog'
import { problemDetail } from '../shared/api/client'
import { awardRoomPoints, closeRoom, getRoom, manualRoomCheckIn, openRoom, removeRoomCheckIn, restartRoomQR, rotateRoomQR } from '../shared/api/ops/room'
import { qk } from '../shared/api/keys'
import type { Room, RosterEntry } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { Button, buttonClass } from '../shared/ui/button'
import { BackLink, TextLink, textLinkClass } from '../shared/ui/link'
import { BottomDialog } from '../shared/ui/dialog'
import { ConfirmDialog } from '../shared/ui/form'

// The room screen. This is the product: one loud object (the code), one loud
// number (the counter), and a roster where the exception carries the ink.
export function RoomRoute() {
  const params = useParams()
  const sessionId = Number(params.sessionId)

  // The stream hook runs before the query: its open state chooses between
  // pushed updates and the 10s poll below, so the chip and the fetching
  // behaviour can never disagree about whether anything is live.
  const streamOpen = useRoomStream(sessionId, Number.isFinite(sessionId))

  const room = useQuery({
    queryKey: qk.room(sessionId),
    queryFn: () => getRoom(sessionId),
    enabled: Number.isFinite(sessionId),
    staleTime: 5_000,
    // While the stream is down (connecting, reconnecting or closed) the
    // roster would otherwise freeze, so poll slowly until it reopens.
    // A healthy stream patches from events; a slow 30s reconciliation
    // read still runs so a missed event converges (S08). Down: poll 10s.
    refetchInterval: streamOpen ? 30_000 : 10_000,
  })

  const queryClient = useQueryClient()
  const [ending, setEnding] = useState(false)
  const endRoom = useMutation({
    mutationFn: () => closeRoom(sessionId),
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
        <BackLink to="/courses" className="ml-4">
          Back to courses
        </BackLink>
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
          <p className="text-sub text-secondary">{session.name}</p>
          <div className="flex-1" />
          <TextLink to={`/courses/${session.course_id}`}>Class list</TextLink>
        </div>

        <div className="mt-8 max-w-[32rem] rounded-xl border border-line bg-surface p-6">
          <p className="text-md font-medium text-ink">
            {session.status === 'closed' ? 'This class is closed' : 'This class has not started'}
          </p>
          <p className="mt-1 text-sub text-secondary">
            {session.status === 'closed'
              ? 'The roster is kept. Open the class again to show a QR code for check-in.'
              : 'Open the class to show a QR code and take check-ins.'}
          </p>
          <OpenRoomButton sessionId={sessionId} label={session.status === 'closed' ? 'Open QR code to check in again' : 'Open QR code to check in'} />
        </div>

        <Roster roster={roster} sessionId={sessionId} closed={session.status === 'closed'} sessionLimit={session.limit_participation_points} />
      </section>
    )
  }

  return (
    <section>
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h1 className="text-lg">{session.campaign.name}</h1>
        <p className="text-sub text-secondary">
          {session.name} · {session.campaign.points} points per student
          {session.campaign.limit_per_student ? ` · max ${session.campaign.limit_per_student}` : ''}
        </p>
        <div className="flex-1" />
        <ConnectionState streamOpen={streamOpen} />
        <Link
          to={`/rooms/${sessionId}/absences`}
          className={buttonClass({ variant: 'secondary', size: 'xs' })}
        >
          Absences
        </Link>
        <Button variant="dangerQuiet" size="xs" onClick={() => setEnding(true)}>
          End class
        </Button>
        <TextLink to={`/courses/${session.course_id}`}>Class list</TextLink>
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
          <p className="mt-1 text-sub text-secondary">checked in</p>

          {notIn.length > 0 ? (
            <p className="mt-1 text-sub text-secondary">
              {notIn.length} not yet in
            </p>
          ) : (
            <p className="mt-1 text-sub text-secondary">Everyone is in</p>
          )}

          <Roster roster={roster} sessionId={sessionId} sessionLimit={session.limit_participation_points} />
        </div>
      </div>

      <ConfirmDialog
        open={ending}
        title="End this class?"
        description="Students can no longer check in. The roster is kept, and the class can be opened again."
        confirmLabel="End class"
        busy={endRoom.isPending}
        error={
          endRoom.isError
            ? problemDetail(endRoom.error, 'The class could not be ended. Try again.')
            : null
        }
        onConfirm={() => endRoom.mutate()}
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
  closed = false,
  sessionLimit,
}: {
  entry: RosterEntry
  sessionId: number
  readOnly?: boolean
  // closed: the class has ended. Manual check-in and undo stay hidden,
  // but a checked-in student can still be given participation points.
  closed?: boolean
  sessionLimit?: number
}) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [manualOpen, setManualOpen] = useState(false)
  const [undoConfirmOpen, setUndoConfirmOpen] = useState(false)
  const [undoError, setUndoError] = useState<string | null>(null)
  const checkedIn = entry.checked_in

  const undo = useMutation({
    mutationFn: () =>
      removeRoomCheckIn(sessionId, entry.student_id),
    onSuccess: () => {
      setUndoError(null)
      setUndoConfirmOpen(false)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: (err) => {
      setUndoError(
        problemDetail(err, 'The check-in could not be removed. Try again.')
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

        <span className="num shrink-0 text-sub text-secondary">{entry.wcode}</span>

        {entry.points_awarded > 0 ? (
          <span className="num shrink-0 text-sub text-secondary">+{entry.points_awarded}</span>
        ) : null}

        <span className="flex shrink-0 items-center gap-2">
          {!checkedIn && !readOnly && !closed ? (
            <Button
              variant="secondary"
              size="xs"
              className="shrink-0"
              onClick={() => setManualOpen(true)}
              aria-label={`Mark ${entry.full_name} present manually`}
            >
              Mark present
            </Button>
          ) : null}

          {checkedIn && entry.checkin_source === 'manual' && !readOnly && !closed ? (
            <Button
              variant="secondary"
              size="xs"
              className="shrink-0"
              pending={undo.isPending}
              pendingLabel="Removing"
              onClick={() => setUndoConfirmOpen(true)}
              aria-label={`Remove manual check-in for ${entry.full_name}`}
            >
              Undo
            </Button>
          ) : null}

          {entry.can_award && !readOnly ? (
            <button
              type="button"
              onClick={() => setOpen(true)}
              aria-label={`Award points to ${entry.full_name}`}
              className="flex h-11 w-11 md:h-8 md:w-8 shrink-0 items-center justify-center rounded-sm border border-line text-md text-ink transition-transform duration-140 ease-spring"
            >
              +
            </button>
          ) : (
            <span className="w-11 md:w-8 shrink-0" />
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
        <ConfirmDialog
          open={undoConfirmOpen}
          title={`Remove ${entry.full_name}'s check-in?`}
          description={
            <>
              This removes {entry.full_name}'s attendance record for this class. The student will
              show as not checked in until they check in again or you mark them present.
            </>
          }
          confirmLabel="Remove check-in"
          busy={undo.isPending}
          error={undoError}
          onConfirm={() => {
            setUndoError(null)
            undo.mutate()
          }}
          onClose={() => setUndoConfirmOpen(false)}
        />
      </li>

      {undoError && !undoConfirmOpen ? (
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
  const cap = remaining ?? 1000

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
awardRoomPoints(sessionId, entry.student_id, points),
    onSuccess: () => {
      setServerError(null)
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: (error) => {
      setServerError(problemDetail(error, 'The award failed. Try again.'))
    },
  })

  return (
    <BottomDialog
      open={open}
      onOpenChange={onOpenChange}
      title={entry.full_name}
      description={
        <>
          {entry.wcode}
          {entry.points_awarded > 0 ? ` · ${entry.points_awarded} points this class` : ''}
        </>
      }
    >

          <div className="mt-6 flex items-center gap-3">
            <label htmlFor="points" className="text-sub font-medium text-ink">
              Points
            </label>
            <input
              id="points"
              type="number"
              min={1}
              max={remaining ?? 1000}
              disabled={award.isPending}
              value={points}
              onChange={(event) => setPoints(Number(event.target.value))}
              className="num h-11 md:h-10 w-24 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
            />
            <p className="text-sub text-secondary">
              {remaining !== null ? `Up to ${remaining} more this class` : 'Maximum 1000 per award'}
            </p>
          </div>

          {serverError ? (
            <p role="alert" className="mt-4 text-sub text-red">
              {serverError}
            </p>
          ) : null}

          <div className="mt-8 flex items-center gap-3">
            <Button
              className="flex-1"
              pending={award.isPending}
              pendingLabel="Awarding"
              disabled={!(points >= 1 && points <= cap)}
              onClick={() => {
                setServerError(null)
                award.mutate()
              }}
            >
              Award {points} points
            </Button>
            <Dialog.Close asChild>
              <Button variant="quiet">Cancel</Button>
            </Dialog.Close>
          </div>
    </BottomDialog>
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
manualRoomCheckIn(sessionId, entry.student_id, note.trim()),
    onSuccess: () => {
      setServerError(null)
      setNote('')
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: (err) => {
      setServerError(
        problemDetail(err, 'The student could not be marked present. Try again.')
      )
    },
  })

  const ready = note.trim().length >= 3

  return (
    <BottomDialog
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next)
        if (!next) {
          setNote('')
          setServerError(null)
        }
      }}
      title={entry.full_name}
      description={`${entry.wcode} · Manual check-in records attendance with your note. Class points are given separately with the + button.`}
    >

          <label htmlFor={`manual-note-${entry.student_id}`} className="mt-6 block text-sub font-medium text-ink">
            Why is this manual?
          </label>
          <input
            id={`manual-note-${entry.student_id}`}
            type="text"
            value={note}
            disabled={mark.isPending}
            onChange={(event) => setNote(event.target.value)}
            placeholder="Phone battery dead"
            className="mt-2 h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          />
          <p className="mt-2 text-sub text-secondary">At least 3 characters. Kept in the audit history.</p>

          {serverError ? (
            <p role="alert" className="mt-4 text-sub text-red">
              {serverError}
            </p>
          ) : null}

          <div className="mt-8 flex items-center gap-3">
            <Button
              className="flex-1"
              pending={mark.isPending}
              pendingLabel="Marking…"
              disabled={!ready}
              onClick={() => {
                setServerError(null)
                mark.mutate()
              }}
            >
              Mark present
            </Button>
            <Dialog.Close asChild>
              <Button variant="quiet">Cancel</Button>
            </Dialog.Close>
          </div>
    </BottomDialog>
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
    mutationFn: () => rotateRoomQR(sessionId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    // A refused rotation resyncs from the server (the panel then shows
    // the finished state) instead of leaving a stale code on screen.
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
  })

  // Restart on its own mutation: the exhausted panel's one button must
  // reset the cycle, show pending while it does, and never double-fire.
  const restart = useMutation({
    mutationFn: () => restartRoomQR(sessionId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
  })

  // When the TTL drains, ask for the next code. A dead code left on screen is
  // the worst state this panel can be in, so exhaustion is a full-panel state.
  const rotateRef = useRef(rotate.mutate)
  rotateRef.current = rotate.mutate

  useEffect(() => {
    if (rotate.isPending || exhausted || remaining > 0 || rotation < 0) {
      return
    }
    rotateRef.current()
  }, [exhausted, remaining, rotation, rotate.isPending])

  if (exhausted) {
    return (
      <div className="flex flex-col items-center justify-center rounded-xl border border-line bg-surface p-8 text-center">
        <p className="text-md font-medium text-ink">This code has finished its cycle</p>
        <p className="mt-1 text-sub text-secondary">
          The room is still open. Start a new cycle when the class is ready.
        </p>
        <Button className="mt-6" pending={restart.isPending} pendingLabel="Starting…" onClick={() => restart.mutate()}>
          Start a new code
        </Button>
      </div>
    )
  }

  return (
    <div className="flex flex-col items-center rounded-xl border border-line bg-surface p-8">
      <p className="text-sub text-secondary">{rotation > 0 ? 'Scan to check in' : 'Scan to check in'}</p>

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
          className="h-full w-full origin-left bg-teal transition-transform duration-200 ease-linear"
          style={{ transform: `scaleX(${Math.max(0, Math.min(1, remaining / 45))})` }}
        />
      </div>

      <p className="num mt-2 text-sub text-secondary">
        {remaining > 0 ? `New code in ${formatSeconds(remaining)}` : 'Getting a new code'}
      </p>

      <button
        type="button"
        onClick={() => rotateRef.current()}
        disabled={rotate.isPending}
        aria-busy={rotate.isPending}
        className={`mt-2 -mx-2 px-2 ${textLinkClass} disabled:opacity-60`}
      >
        {rotate.isPending ? 'Getting a new code…' : 'Show a new code now'}
      </button>
    </div>
  )
}

// Live only while the stream is open. Any other state (connecting,
// reconnecting, closed) is shown as reconnecting, backed by the room
// query's 10s poll — never by how recently a fetch happened to finish.
function ConnectionState({ streamOpen }: { streamOpen: boolean }) {
  return (
    <span className="flex items-center gap-1.5 text-sub text-secondary">
      <span
        aria-hidden="true"
        className={['h-1.5 w-1.5 rounded-full', streamOpen ? 'bg-teal' : 'bg-muted'].join(' ')}
      />
      {streamOpen ? 'Live' : 'Reconnecting · updating every 10s'}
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
// Patching, not refetching: that is what makes a scan land in 240ms. It also
// returns whether the stream is open, which drives both the connection chip
// and the room query's polling fallback in RoomRoute.
function useRoomStream(sessionId: number, enabled: boolean) {
  const queryClient = useQueryClient()
  const [streamOpen, setStreamOpen] = useState(false)

  useEffect(() => {
    if (!enabled) {
      setStreamOpen(false)
      return
    }

    const source = new EventSource(`/api/v1/sessions/${sessionId}/stream`)

    // Authoritative refresh for events whose wire shape cannot carry the
    // totals (points-only awards, and QR scans that may have auto-awarded):
    // never synthesize points_awarded/can_award from possibly-duplicate
    // events. Bursts coalesce to one fetch in flight plus at most one
    // trailing fetch when events arrive during it.
    let disposed = false
    let refreshInFlight = false
    let refreshPending = false
    const scheduleRefresh = () => {
      if (disposed) {
        return
      }
      if (refreshInFlight) {
        refreshPending = true
        return
      }
      refreshInFlight = true
      void (async () => {
        try {
          do {
            refreshPending = false
            await queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
          } while (refreshPending && !disposed)
        } finally {
          refreshInFlight = false
        }
      })()
    }

    source.addEventListener('checkin', (event) => {
      const payload = JSON.parse((event as MessageEvent<string>).data) as {
        student_id: string
        checked_in_at?: string
        source?: string
        full_name?: string
        wcode?: string
        points_awarded?: number
        awarded_by?: string
        added_by?: string
        removed_by?: string
      }

      // The four producers fill disjoint fields. A class award is
      // points-only (points_awarded/awarded_by, no source or time): it
      // must never be read as an attendance change, so an absent student
      // stays absent, with no time/source and no headcount move.
      const isRemoval = Boolean(payload.removed_by)
      const isAttendance = Boolean(payload.source || payload.checked_in_at)
      const isPoints = payload.points_awarded != null || Boolean(payload.awarded_by)

      if (!isRemoval && !isAttendance) {
        scheduleRefresh()
        return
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
            // Manual events carry the staff name as added_by (the actor);
            // full_name is absent on that wire shape and is the student's.
            added_by: payload.source === 'manual' ? payload.added_by : undefined,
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

      // A scan may have auto-awarded points the wire does not carry, and a
      // combined points+attendance event would too: take totals/can_award
      // from the server. Manual check-ins and removals award nothing, so
      // their attendance patch above stands on its own.
      if (!isRemoval && (isPoints || payload.source !== 'manual')) {
        scheduleRefresh()
      }
    })

    source.addEventListener('qr', () => {
      // The new code arrives in the room payload, so one refetch keeps every
      // open screen on the same rotation.
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    })

    source.addEventListener('session', () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    })

    // A resync event means this stream missed events it cannot replay
    // (server restart, evicted gap): patching is no longer sound, so
    // refetch the room's authoritative state.
    source.addEventListener('resync', () => {
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    })

    // EventSource reconnects itself after an error (readyState returns to
    // CONNECTING); a CLOSED readyState is terminal, so close the source.
    // Either way the stream is not open: mark it down so the chip stops
    // claiming "Live" and the room query polls every 10s until onopen
    // marks it live again and polling stops.
    // S08 restart continuity: the server cannot prove continuity when a
    // fresh hub has published exactly the client's lastID events (the
    // ids look exactly like being caught up), so a reconnect may be
    // handed a stream that silently skipped the restart gap. The
    // mitigation lives here: the FIRST open may skip the refetch -- the
    // room query mounted with this stream and already holds fresh
    // server state -- but every subsequent open is a reconnect and must
    // ALWAYS invalidate the room query, with no time throttle. A 3s
    // suppression window let a fast flap (error, reopen within 3s)
    // keep patching from a stale cache indefinitely across flaps.
    // Residual ambiguity remains between the refetch's own start and
    // the reconnect: events in that sliver rely on the stream's replay
    // and the 30s reconciliation poll, which is why both exist.
    let hasOpened = false
    const markOpen = () => {
      setStreamOpen(true)
      if (hasOpened) {
        void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
      } else {
        hasOpened = true
      }
    }
    const markDown = () => setStreamOpen(false)
    source.onopen = markOpen
    source.onerror = () => {
      markDown()
      if (source.readyState === EventSource.CLOSED) {
        source.close()
      }
    }
    source.addEventListener('close', markDown)

    return () => {
      disposed = true
      source.onopen = null
      source.onerror = null
      source.removeEventListener('close', markDown)
      source.close()
      setStreamOpen(false)
    }
  }, [enabled, queryClient, sessionId])

  return streamOpen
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
  closed = false,
  sessionLimit,
}: {
  roster: RosterEntry[]
  sessionId: number
  readOnly?: boolean
  closed?: boolean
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
          closed={closed}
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
    mutationFn: () => openRoom(sessionId),
    onSuccess: (data) => {
      setError(null)
      queryClient.setQueryData(qk.room(sessionId), data)
    },
    onError: (err) => {
      setError(problemDetail(err, 'The class could not open. Try again.'))
    },
  })

  return (
    <div className="mt-6">
      <Button size="lg" pending={open.isPending} pendingLabel="Opening" onClick={() => open.mutate()}>
        {label}
      </Button>
      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}
    </div>
  )
}

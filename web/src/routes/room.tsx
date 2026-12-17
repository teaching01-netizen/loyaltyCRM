import { Pagination, pageRows, usePage } from '../shared/ui/pagination'
import { newOperationId } from '../shared/operation-id'
import { snackbar } from '../shared/snackbar'
import { meQuery } from '../shared/api/ops/session'
import { useFilter, useListContext } from '../shared/use-filter'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import * as Dialog from '@radix-ui/react-dialog'
import { post, problemDetail } from '../shared/api/client'
import { awardRoomPoints, closeRoom, getRoom, manualRoomCheckIn, openRoom, removeRoomCheckIn, restartRoomQR, rotateRoomQR } from '../shared/api/ops/room'
import { getCourse } from '../shared/api/ops/courses'
import { qk } from '../shared/api/keys'
import type { Room, RosterEntry } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { Button, buttonClass } from '../shared/ui/button'
import { BackLink, TextLink, textLinkClass } from '../shared/ui/link'
import { BottomDialog } from '../shared/ui/dialog'
import { SearchField, ConfirmDialog } from '../shared/ui/form'
import { ChevronRight } from '../shared/ui/icons'

// The room screen. This is the product: one loud object (the code), one loud
// number (the counter), and a roster where the exception carries the ink.
type RoomEdit = { kind: 'award' | 'manual'; entry: RosterEntry }
export function RoomRoute() {
  const { source, linkState } = useListContext()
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

  // The room payload names the class, not its course. The breadcrumb needs
  // the course name; the course page usually warmed this cache already.
  const course = useQuery({
    queryKey: qk.course(room.data?.session.course_id ?? 0),
    queryFn: () => getCourse(room.data!.session.course_id),
    enabled: Boolean(room.data),
    staleTime: 30_000,
  })

  const queryClient = useQueryClient()
  const [edit, setEdit] = useState<RoomEdit>()
  const [ending, setEnding] = useState(false)
  const [presenting, setPresenting] = useState<number>()
  // Roster tools sit in the room toolbar above the list, so their state is
  // owned here; the roster itself only filters the rows it is given.
  const [search, setSearch] = useFilter('search')
  const [missingFilter, setMissingFilter] = useFilter('missing')
  const missing = missingFilter === '1'
  const trigger = useRef<HTMLButtonElement>(null)
  const open = useMutation({
    mutationFn: async () => {
      await queryClient.cancelQueries({ queryKey: qk.room(sessionId) })
      return openRoom(sessionId)
    },
    onSuccess: (data) => {
      queryClient.setQueryData(qk.room(sessionId), data)
      void queryClient.invalidateQueries({queryKey:qk.coursesPrefix()})
      void queryClient.invalidateQueries({queryKey:qk.course(data.session.course_id)})
    },
  })
  useEffect(() => {
    if (room.data?.session.status !== 'live') setPresenting(undefined)
  }, [sessionId, room.data?.session.status])

  const pause = useMutation({
    mutationFn: (paused: boolean) => paused ? restartRoomQR(sessionId) : post(`/sessions/${sessionId}/qr/pause`),
    onSuccess: (_, paused) => {
      if (!paused) queryClient.setQueryData<Room>(qk.room(sessionId), old =>
        old && {...old, qr: {...old.qr, paused: true, svg: '', token: ''}})
    },
    onSettled: () => queryClient.invalidateQueries({queryKey:qk.room(sessionId)}),
  })
  const endRoom = useMutation({
    mutationFn: () => closeRoom(sessionId),
    onSuccess: () => {
      setEnding(false)
      void queryClient.invalidateQueries({queryKey:qk.coursesPrefix()})
      void queryClient.invalidateQueries({queryKey:['course']})
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
  })

  if (!Number.isFinite(sessionId)) {
    return <p className="text-base text-ink">That class address is not valid.</p>
  }

  if (!room.data) {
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
  // Keep the editor outside filtered rows. Live roster updates and room
  // closure must never unmount a teacher's unfinished note or award.
  const current = edit && roster.find(row => row.student_id === edit.entry.student_id)
  const editable = session.status === 'live' || session.status === 'closed'
  const editor = edit && (edit.kind === 'award' ?
    <AwardSheet key={`award-${sessionId}-${edit.entry.student_id}`} open entry={current ?? edit.entry} sessionId={sessionId}
      blocked={!editable || !current?.can_award} sessionLimit={session.limit_participation_points}
      onOpenChange={() => setEdit(undefined)} /> :
    <ManualSheet key="manual" open entry={current ?? edit.entry} sessionId={sessionId}
      blocked={!editable || !current || current.checked_in} onOpenChange={() => setEdit(undefined)} />)
  const notIn = roster.filter((entry) => !entry.checked_in)

  const live = session.status === 'live'
  const showQR = (
    <Button ref={trigger} size="sm" aria-haspopup="dialog"
      pending={!live && open.isPending} pendingLabel={live ? undefined : "Opening…"}
      onClick={() => {
        setPresenting(sessionId)
        if (!live && !open.isPending) open.mutate()
      }}>
      QR Code for Check-In
    </Button>
  )
  const presentation = (
    <Dialog.Root open={presenting === sessionId} onOpenChange={value => { if (!value) setPresenting(undefined) }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-ink/60" />
        <Dialog.Content className="qr-presentation fixed inset-0 z-dialog m-auto flex h-fit max-h-[96dvh] w-[94vw] max-w-[56rem] flex-col items-center gap-2 overflow-y-auto rounded-xl bg-white p-4 text-center text-ink shadow-sheet focus:outline-none"
          onCloseAutoFocus={event => {
            event.preventDefault()
            trigger.current?.focus({ preventScroll: true })
          }}>
          <Dialog.Close aria-label="Close QR code" className="absolute right-1 top-1 size-11 rounded-md text-xl hover:bg-subtle">×</Dialog.Close>
          <Dialog.Title className="w-full truncate px-10 text-lg font-semibold">{session.name}</Dialog.Title>
          <Dialog.Description className="text-sub text-secondary">Scan with your phone camera to check in</Dialog.Description>
          {!live ? open.isError ? (
            <div role="alert">
              <p>{problemDetail(open.error, 'The class could not open. Try again.')}</p>
              <Button onClick={() => open.mutate()}>Try again</Button>
            </div>
          ) : <p role="status">Opening class…</p> : qr.paused ? (
            <p role="status">QR check-in is paused.</p>
          ) : room.isError ? (
            <div role="alert">
              <p>Connection lost. Reconnecting…</p>
              <Button pending={room.isFetching} pendingLabel="Retrying…" onClick={() => void room.refetch()}>Retry</Button>
            </div>
          ) : (
            <QrPanel qr={qr} sessionId={sessionId} />
          )}
          <p className="num text-sub" aria-live="polite">{session.checked_in} / {session.enrolled} checked in</p>
          <Dialog.Close asChild><Button variant="secondary">Close</Button></Dialog.Close>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )

  // A class that is not open gets no code. The room says which state it is in
  // and offers the one action that changes it, because a projected code that
  // nobody can use is the worst thing this screen can show.
  if (session.status === 'cancelled') return <section>{editor}<h1>This class is cancelled</h1><TextLink state={{staffList:source}} to={`/courses/${session.course_id}`}>Class list</TextLink></section>
  if (session.status !== 'live') {
    return (
      <section>
        {presentation}
        {editor}
        {room.isError && queryGate(room, 'the room')}

        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <RoomBreadcrumb course={course.data} sessionName={session.name} source={source} />
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            {session.status === 'closed' && (
              <Link state={linkState} to={`/rooms/${sessionId}/absences`}
                className={buttonClass({ variant: 'secondary', size: 'xs' })}>
                Absences
              </Link>
            )}
          </div>
        </div>

        <RoomToolbar search={search} onSearch={setSearch} missing={missing}
          onToggleMissing={() => setMissingFilter(missing ? '' : '1')}>
          {showQR}
        </RoomToolbar>

        <p className="mt-3 max-w-content text-sub text-secondary">
          <span className="font-medium text-ink">
            {session.status === 'closed' ? 'This class is closed' : 'This class has not started'}
          </span>.{' '}
          {session.status === 'closed'
            ? 'The roster is kept. Open the class again to show a QR code for check-in.'
            : 'Open the class to show a QR code and take check-ins.'}
        </p>

        <Roster roster={roster} sessionId={sessionId} readOnly={session.status !== 'closed'} onEdit={setEdit}
          search={search} missing={missing} onReset={() => setSearch('', ['missing'])} />
      </section>
    )
  }

  return (
    <section>
      {presentation}
      {editor}
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <RoomBreadcrumb course={course.data} sessionName={session.name} source={source} />
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <Link
            state={linkState} to={`/rooms/${sessionId}/absences`}
            className={buttonClass({ variant: 'secondary', size: 'xs' })}
          >
            Absences
          </Link>
          <Button variant="dangerQuiet" size="xs" onClick={() => setEnding(true)}>
            End class
          </Button>
        </div>
      </div>

      <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-sub text-secondary">
        <span>
          {session.campaign.name !== session.name ? `${session.campaign.name} · ` : ''}
          {session.campaign.points} points per student
          {session.campaign.limit_per_student
            ? `, max ${session.campaign.limit_per_student === 1 ? 'once' : `${session.campaign.limit_per_student} times`}`
            : ''}
        </span>
        <ConnectionState streamOpen={streamOpen} />
      </p>

      <RoomToolbar search={search} onSearch={setSearch} missing={missing}
        onToggleMissing={() => setMissingFilter(missing ? '' : '1')}>
        <Button size="sm" variant="secondary" pending={pause.isPending} pendingLabel="Updating…"
          onClick={() => pause.mutate(Boolean(qr.paused))}>{qr.paused ? 'Resume QR' : 'Pause QR'}</Button>
        {showQR}
      </RoomToolbar>

      {pause.isError && <p role="alert" className="mt-2 text-sub text-red">{problemDetail(pause.error,'Could not change QR check-in. Try again.')}</p>}
      {qr.paused && <p role="status" className="mt-2 text-sub text-secondary">QR check-in is paused. Resume to issue a new code.</p>}

      {room.isError && queryGate(room, 'the room')}
      <div className="live-class mt-6 grid gap-6">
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

          <Roster roster={roster} sessionId={sessionId} onEdit={setEdit}
            search={search} missing={missing} onReset={() => setSearch('', ['missing'])} />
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

// The room's breadcrumb: the course it belongs to, then the class itself.
// The course links back to its class list; the class is the current page.
function RoomBreadcrumb({
  course,
  sessionName,
  source,
}: {
  course?: { course_id: number; name: string }
  sessionName: string
  source?: string
}) {
  return (
    <nav aria-label="Breadcrumb" className="min-w-0">
      <ol className="flex items-center gap-x-2">
        {course ? (
          <>
            <li className="min-w-0">
              <Link state={{staffList: source}} to={`/courses/${course.course_id}`}
                className="block truncate text-lg font-medium text-ink underline-offset-4 hover:underline">
                {course.name}
              </Link>
            </li>
            <li aria-hidden="true" className="shrink-0 text-muted"><ChevronRight /></li>
          </>
        ) : null}
        <li className="min-w-0">
          <h1 aria-current="page" className="truncate text-lg! font-normal! tracking-normal! text-secondary">{sessionName}</h1>
        </li>
      </ol>
    </nav>
  )
}

// Search and the QR action share one row, search left, action right: the
// roster below is what the teacher reads, not the chrome above it.
function RoomToolbar({
  search,
  onSearch,
  missing,
  onToggleMissing,
  children,
}: {
  search: string
  onSearch: (value: string) => void
  missing: boolean
  onToggleMissing: () => void
  children: ReactNode
}) {
  return (
    <div className="mt-4 flex flex-wrap items-center gap-2">
      <div className="w-full min-w-0 md:max-w-search">
        <SearchField label="Search roster" placeholder="Name or W-code" value={search} onQueryChange={onSearch} />
      </div>
      <button type="button" className="staff-filter" aria-pressed={missing}
        onClick={onToggleMissing}>Missing only</button>
      <div className="flex-1" />
      <div className="ml-auto flex flex-wrap items-center gap-2">{children}</div>
    </div>
  )
}

// StudentRow. The ring and the check carry presence, never a colour: it survives
// a projector, a monochrome screenshot and a colour-blind teacher.
function StudentRow({
  ledgerState,
  entry,
  sessionId,
  readOnly = false,
  onEdit,
}: {
  ledgerState?: { staffList: string }
  entry: RosterEntry
  sessionId: number
  readOnly?: boolean
  onEdit: (edit: RoomEdit) => void
}) {
  const queryClient = useQueryClient()
  const [correction, setCorrection] = useState<NonNullable<RosterEntry['correctable_awards']>[number]>()
  const reverse = useMutation({
    mutationFn: (id: number) => post(`/awards/${id}/correct`, { reason: 'Incorrect classroom award' }),
    onSuccess: () => {
      snackbar.show('Award reversed.')
      setCorrection(undefined)
      void queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
    },
  })
  const [undoConfirmOpen, setUndoConfirmOpen] = useState(false)
  const [undoError, setUndoError] = useState<string | null>(null)
  const checkedIn = entry.checked_in

  const undo = useMutation({
    mutationFn: () =>
      removeRoomCheckIn(sessionId, entry.student_id),
    onSuccess: () => {
      snackbar.show('Manual check-in removed.')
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
      <li className="flex flex-wrap items-center gap-3 border-b border-line py-2.5">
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
            'min-w-24 flex-1 break-words text-base',
            checkedIn ? 'text-muted' : 'font-medium text-ink',
          ].join(' ')}
        >
          {ledgerState ? <Link className="underline underline-offset-2" state={ledgerState}
            to={`/students/${entry.student_id}`}>{entry.full_name}</Link> : entry.full_name}
          <span className="sr-only">{checkedIn ? ', checked in' : ', not checked in'}</span>
          <span className="num block text-sub text-secondary">
            <span className="whitespace-nowrap">{entry.wcode}</span>
            {entry.points_awarded > 0 && <span className="ml-2">+{entry.points_awarded}</span>}
          </span>
        </span>

        <span className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-2">
          {!checkedIn && !readOnly ? (
            <Button
              variant="secondary"
              size="xs"
              className="shrink-0"
              onClick={() => onEdit({kind: 'manual', entry})}
              aria-label={`Mark ${entry.full_name} present manually`}
            >
              Mark present
            </Button>
          ) : null}

          {checkedIn && entry.checkin_source === 'manual' && !readOnly ? (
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

          {!readOnly && entry.correctable_awards?.map((award, index) => (
            <Button key={award.entry_id} size="xs" variant="quiet"
              aria-label={`Correct ${award.points} points for ${entry.full_name}, award ${index + 1}`}
              onClick={() => { reverse.reset(); setCorrection(award) }}>Correct +{award.points}</Button>
          ))}
          {correction && <ConfirmDialog open title={`Reverse award for ${entry.full_name}?`}
            description={<><span className="font-mono">{entry.wcode}</span> · {new Date(correction.created_at).toLocaleString()} · Subtract {correction.points} points. The original award stays in the ledger.</>}
            confirmLabel={`Reverse ${correction.points} points`} busy={reverse.isPending}
            error={reverse.isError ? problemDetail(reverse.error, 'Could not reverse the award. Try again.') : null}
            onConfirm={() => reverse.mutate(correction.entry_id)} onClose={() => setCorrection(undefined)} />}
          {entry.can_award && !readOnly ? (
            <button
              type="button"
              onClick={() => onEdit({kind: 'award', entry})}
              aria-label={`Award points to ${entry.full_name}`}
              className={buttonClass({ variant: 'secondary', size: 'xs' })}
            >
              + Points
            </button>
          ) : (
            <span className="w-11 md:w-8 shrink-0" />
          )}
        </span>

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
  blocked,
  open,
  onOpenChange,
  entry,
  sessionId,
  sessionLimit,
}: {
  blocked: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
  entry: RosterEntry
  sessionId: number
  sessionLimit?: number
}) {
  const queryClient = useQueryClient()
  const [amount, setAmount] = useState('10')
  const points = Number(amount)
  const [serverError, setServerError] = useState<string | null>(null)
  // What this student may still receive this class. Null means the class
  // sets no per-class cap; the global per-award ceiling (1000) still binds.
  const remaining = sessionLimit != null ? Math.max(0, sessionLimit - entry.points_awarded) : null
  const cap = remaining ?? 1000

  useEffect(() => {
    if (open) {
      setAmount(String(Math.min(10, Math.max(1, cap))))
      setServerError(null)
    }
    // Reset on open only: remaining changes while the sheet is up (a scan
    // lands) must not rewrite what the teacher is typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const [operationId] = useState(newOperationId)
  const award = useMutation({
    mutationFn: () => awardRoomPoints(sessionId, entry.student_id, points, operationId),
    onSuccess: () => {
      snackbar.show(`Awarded ${points} points to ${entry.wcode}.`)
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
      dismissible={!award.isPending}
      onOpenChange={onOpenChange}
      title={entry.full_name}
      description={
        <>
          <span className="num whitespace-nowrap">{entry.wcode}</span>
          {entry.points_awarded > 0 ? ` · ${entry.points_awarded} points this class` : ''}
        </>
      }
    >

          {blocked && <p role="alert">This award is no longer available. Your draft is still here.</p>}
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
              value={amount}
              onChange={(event) => setAmount(event.target.value)}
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
              disabled={blocked || !Number.isInteger(points) || points < 1 || points > cap}
              onClick={() => {
                setServerError(null)
                award.mutate()
              }}
            >
              {amount ? `Award ${amount} points` : 'Award points'}
            </Button>
            <Dialog.Close asChild>
              <Button variant="quiet" disabled={award.isPending}>Cancel</Button>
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
  blocked,
  open,
  onOpenChange,
  entry,
  sessionId,
}: {
  blocked: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
  entry: RosterEntry
  sessionId: number
}) {
  const queryClient = useQueryClient()
  const [note, setNote] = useState('')
  const [serverError, setServerError] = useState<string | null>(null)

  const mark = useMutation({
    mutationFn: () => manualRoomCheckIn(sessionId, entry.student_id, note.trim()),
    onSuccess: () => {
      snackbar.show(`${entry.wcode} marked present.`)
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
      dismissible={!mark.isPending}
      onOpenChange={(next) => {
        onOpenChange(next)
        if (!next) {
          setNote('')
          setServerError(null)
        }
      }}
      title={entry.full_name}
      description={<><span className="num whitespace-nowrap">{entry.wcode}</span> · Manual check-in records attendance with your note. Class points are given separately with + Points.</>}
    >

          {blocked && <p role="alert">Attendance changed. Review the roster before marking this student present.</p>}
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
              disabled={blocked || !ready}
              onClick={() => {
                setServerError(null)
                mark.mutate()
              }}
            >
              Mark present
            </Button>
            <Dialog.Close asChild>
              <Button variant="quiet" disabled={mark.isPending}>Cancel</Button>
            </Dialog.Close>
          </div>
    </BottomDialog>
  )
}

function QrPanel({ qr, sessionId }: { qr: Room['qr']; sessionId: number }) {
  const { svg, rotation, expires_at: expiresAt, cycle_exhausted: exhausted } = qr
  const queryClient = useQueryClient()
  const [, tick] = useState(0)
  const remaining = secondsLeft(expiresAt)
  useEffect(() => {
    let timer: number | undefined
    function refresh() {
      window.clearTimeout(timer)
      tick(value => value + 1)
      const ms = Date.parse(expiresAt) - Date.now()
      if (ms > 0) timer = window.setTimeout(refresh, ms % 1000 || 1000)
    }
    refresh()
    document.addEventListener('visibilitychange', refresh)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [expiresAt])

  // A refresh can outlive the dialog. Wait for its room read before retrying.
  const mutationKey = ['room-qr', sessionId]
  const refreshing = useIsMutating({ mutationKey }) > 0
  const resync = () => queryClient.invalidateQueries({ queryKey: qk.room(sessionId) })
  const rotate = useMutation({
    mutationKey,
    mutationFn: () => rotateRoomQR(sessionId, expiresAt),
    onSettled: resync,
  })
  const restart = useMutation({
    mutationKey,
    mutationFn: () => restartRoomQR(sessionId),
    onSettled: resync,
  })

  // When the TTL drains, ask for the next code. A dead code left on screen is
  // the worst state this panel can be in, so exhaustion is a full-panel state.
  const rotateRef = useRef(rotate.mutate)
  rotateRef.current = rotate.mutate

  const attempted = useRef('')
  useEffect(() => {
    if (refreshing || exhausted || remaining > 0 || rotation < 0) {
      return
    }
    const key = [sessionId, rotation, expiresAt].join('/')
    if (attempted.current === key || secondsLeft(expiresAt) > 0) return
    attempted.current = key
    rotateRef.current()
  }, [sessionId, expiresAt, exhausted, remaining, rotation, refreshing])

  if (exhausted && secondsLeft(expiresAt) <= 0) {
    return (
      <div className="flex flex-col items-center justify-center rounded-xl border border-line bg-surface p-8 text-center">
        <p className="text-md font-medium text-ink">This code has finished its cycle</p>
        <p className="mt-1 text-sub text-secondary">
          The room is still open. Start a new cycle when the class is ready.
        </p>
        {restart.isError && <p role="alert">{problemDetail(restart.error, "Could not restart. Try again.")}</p>}
        <Button className="mt-6" pending={refreshing} pendingLabel="Starting…" onClick={() => restart.mutate()}>
          Start a new code
        </Button>
      </div>
    )
  }

  return (
    <>
      {remaining > 0 && svg && (
        <div role="img" aria-label="Class check-in QR code"
          className="qr-symbol aspect-square shrink-0 [&>svg]:h-full [&>svg]:w-full"
          dangerouslySetInnerHTML={{ __html: svg }} />
      )}
      <p className="num text-base font-medium" role="timer">
        {remaining > 0 && svg ? `${exhausted ? 'Expires' : 'Refreshes'} in ${formatSeconds(remaining)}` :
          rotate.isError ? 'Could not refresh. Try again below.' : 'Getting a new code'}
      </p>
      <button
        type="button"
        onClick={() => rotateRef.current()}
        disabled={refreshing || exhausted}
        aria-busy={refreshing}
        className={`mt-2 -mx-2 px-2 ${textLinkClass} disabled:opacity-60`}
      >
        {refreshing ? 'Getting a new code…' : 'Show a new code now'}
      </button>
    </>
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
      const closedSession =
        queryClient.getQueryData<Room>(qk.room(sessionId))?.session.status === 'closed'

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
      // from the server. Manual check-ins and removals award nothing, so in
      // a live class their attendance patch above stands on its own.
      // In a closed class a student is only awardable once checked in, and
      // the wire event does not carry can_award: refresh after a manual
      // check-in or undo there so the points control matches the server.
      if (!isRemoval && (isPoints || payload.source !== 'manual')) {
        scheduleRefresh()
      } else if (closedSession) {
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
  return Math.max(0, Math.ceil((target - Date.now()) / 1000))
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
  onEdit,
  search,
  missing,
  onReset,
}: {
  roster: RosterEntry[]
  sessionId: number
  readOnly?: boolean
  onEdit: (edit: RoomEdit) => void
  search: string
  missing: boolean
  onReset: () => void
}) {
  const { linkState } = useListContext()
  const canViewLedger = useQuery(meQuery).data?.permissions.includes('point')
  const notIn = roster.filter((entry) => !entry.checked_in)
  const paging = usePage()
  const term = search.trim().toLowerCase()
  const matches = (missing ? notIn : roster).filter(entry =>
    `${entry.full_name} ${entry.wcode}`.toLowerCase().includes(term))

  return (
    <div className="roster-tools mt-5">
      {(missing || search) && <div className="mt-3 flex items-center justify-between text-sub">
        <span role="status">{matches.length ? `Showing ${matches.length} of ${roster.length}` : 'No matching students'}</span>
        <button type="button" className="p-2 underline" onClick={onReset}>Reset roster</button>
      </div>}
    <ul className="mt-3 border-t border-line">
      {pageRows(matches, paging.page).map((entry) => (
        <StudentRow
          ledgerState={canViewLedger ? linkState : undefined}
          key={entry.student_id}
          entry={entry}
          sessionId={sessionId}
          readOnly={readOnly}
          onEdit={onEdit}
        />
      ))}
    </ul>
    <Pagination {...paging} total={matches.length} />
    </div>
  )
}

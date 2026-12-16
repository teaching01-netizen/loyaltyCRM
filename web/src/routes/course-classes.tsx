import { LocalList } from '../shared/ui/pagination'
import { useListContext } from '../shared/use-filter'
import { meQuery } from '../shared/api/ops/session'
import { Link, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { warmRoom } from '../app/attendance-intent'
import { getCourse } from '../shared/api/ops/courses'
import { qk } from '../shared/api/keys'
import type { Session } from '../shared/api/types'
import { formatDate, formatDateTime, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'
import { buttonClass } from '../shared/ui/button'
import { BackLink } from '../shared/ui/link'
import { ChevronRight } from '../shared/ui/icons'

// One course, opened from the Courses list: the class list first.
// Every attendance session in seq order (closed, live, upcoming), each
// row opening its room. The live/next class also gets one explicit
// shortcut card, so a teacher who needs the room now does not hunt —
// but the row tap itself never jumps rooms silently any more.
export function CourseClassesRoute() {
  const { source } = useListContext()
  const allowed = useQuery(meQuery).data?.permissions.includes('class_attendance') ?? false
  const params = useParams()
  const courseId = Number(params.courseId)
  const valid = Number.isFinite(courseId) && courseId > 0

  const course = useQuery({
    queryKey: qk.course(courseId),
    queryFn: () => getCourse(courseId),
    enabled: valid,
    staleTime: 30_000,
  })

  if (!valid) {
    return (
      <section>
        <BackLink to={source ?? "/courses"}>Back to courses</BackLink>
        <p className="mt-4 text-base text-ink">That course address is not valid.</p>
      </section>
    )
  }

  if (course.isPending || course.isError) {
    return (
      <section>
        <BackLink to={source ?? "/courses"}>Back to courses</BackLink>
        {queryGate(course, 'this course', {
          action: (
            <BackLink to={source ?? "/courses"} className="ml-4">
              Back to courses
            </BackLink>
          ),
        })}
      </section>
    )
  }

  const detail = course.data
  // Sessions arrive in seq order; the first scheduled one is the next
  // class, the same rule the course list's Open room used.
  const live = detail.sessions.find((s) => s.status === 'live')
  const next = detail.sessions.find((s) => s.status === 'scheduled')
  const featured = allowed ? live ?? next : undefined

  return (
    <section>
      <BackLink to={source ?? "/courses"}>Back to courses</BackLink>

      <h1 className="mt-3 text-xl">{detail.name}</h1>
      <p className="mt-1 text-sub text-secondary">
        {formatDate(detail.cycle_start)} to {formatDate(detail.cycle_end)}
        {detail.teacher ? ` · ${detail.teacher}` : ''}
        {` · ${detail.enrolled} ${plural(detail.enrolled, 'student')} enrolled`}
      </p>
      {detail.detail ? <p className="mt-2 text-base text-body">{detail.detail}</p> : null}

      {!allowed && <p role="status">You can view classes. Opening a room requires Class attendance access.</p>}
      {featured ? (
        <div className="mt-6 flex max-w-[36rem] flex-wrap items-center gap-4 rounded-xl border border-line bg-surface p-5">
          <div className="min-w-0 flex-1">
            <p className="text-sub font-medium text-tealdeep">
              {live ? 'Live now' : 'Next class'}
            </p>
            <p className="mt-0.5 truncate text-md font-medium text-ink">{featured.name}</p>
            <p className="mt-0.5 text-sub text-secondary">{sessionWhen(featured)}</p>
          </div>
          <Link state={{staffList: source}}
            to={`/rooms/${featured.session_id}`}
            onPointerEnter={warmRoom}
            onFocus={warmRoom}
            className={buttonClass({ variant: 'primary', size: 'sm' })}
          >
            Open room
          </Link>
        </div>
      ) : null}

      <h2 className="mt-8 text-md font-medium text-ink">Class attendance</h2>
      <p className="mt-0.5 text-sub text-secondary">
        {detail.sessions.length} {plural(detail.sessions.length, 'class', 'classes')}
      </p>

      {detail.sessions.length === 0 ? (
        <p className="py-10 text-base text-ink">No classes scheduled yet for this course.</p>
      ) : (
        <LocalList rows={detail.sessions} label="Search classes" placeholder="Class, campaign, date or status"
          text={row => `${row.name} ${row.campaign.name} ${sessionWhen(row)} ${statusLabel(row)}`}>{visible => (
          <ul className="mt-4 border-t border-line">
            {visible.map((session) => (
              <SessionListRow allowed={allowed} key={session.session_id} session={session} />
            ))}
          </ul>
        )}</LocalList>
      )}
    </section>
  )
}

function SessionListRow({ session, allowed }: { session: Session; allowed: boolean }) {
  const { source } = useListContext()
  const cancelled = session.status === 'cancelled'
  const content = (
    <>
      <div className="min-w-0 flex-1">
        <p className="truncate text-md font-medium text-ink">{session.name}</p>
        <p className="mt-0.5 text-sub text-secondary">
          {[sessionWhen(session), session.campaign.name !== session.name ? session.campaign.name : '']
            .filter(Boolean)
            .join(' · ')}
        </p>
      </div>

      <p className="hidden shrink-0 text-sub text-secondary md:block">
        {statusLabel(session)}
      </p>

      <p className="hidden shrink-0 text-sub text-secondary md:block">
        <span className="num text-ink">{session.checked_in}</span>/{session.enrolled} in
      </p>

      {!allowed ? <span className="md:hidden">{statusLabel(session)}</span> : cancelled ? (
        <span className="shrink-0 text-sub text-secondary">Cancelled</span>
      ) : (
        <span className="inline-flex shrink-0 items-center gap-2">
          <span
            aria-hidden="true"
            className="shrink-0 rounded-pill border border-tealdeep/40 bg-tealsoft px-3 py-1.5 text-sub font-medium text-tealdeep"
          >
            {session.status === 'closed' ? 'View' : 'Open room'}
          </span>
          <ChevronRight className="hidden h-4 w-4 shrink-0 text-muted sm:block" />
        </span>
      )}
    </>
  )

  return (
    <li className="border-b border-line">
      {cancelled || !allowed ? (
        <div className="flex items-center gap-4 py-3">{content}</div>
      ) : (
        <Link state={{staffList: source}}
          to={`/rooms/${session.session_id}`}
          onPointerEnter={warmRoom}
          onFocus={warmRoom}
          className="flex items-center gap-4 py-3 transition-[color,background-color,border-color,opacity,transform] hover:bg-subtle active:bg-subtle"
        >
          {content}
        </Link>
      )}
    </li>
  )
}

function sessionWhen(session: Session): string {
  return session.starts_at ? formatDateTime(session.starts_at) : 'Not scheduled yet'
}

function statusLabel(session: Session): string {
  switch (session.status) {
    case 'live':
      return 'Live'
    case 'scheduled':
      return 'Not started'
    case 'closed':
      return 'Closed'
    case 'cancelled':
      return 'Cancelled'
  }
}

import { Link, useParams } from 'react-router-dom'
import { formatDate, formatDateTime, formatPoints } from '../shared/format'
import type { StudentCourseSession } from '../shared/api/types'
import { useStudentCourseDetail } from '../shared/student-data'
import { SessionCard } from '../shared/session-card'
import { BackIcon, ProgressBar, Skeleton } from '../shared/ui/student'

// One enrolled course, whole term: who teaches it, how much of it the
// student has actually attended (counted by the server, rendered here),
// what is happening now, what was attended or missed, and what is left.
// Reached from a course group on Home; the tab bar stays, with the
// classes tab lit (StudentTabs).
export function StudentCourseRoute() {
  const params = useParams()
  const courseId = Number(params.courseId)
  const detail = useStudentCourseDetail(courseId)

  if (detail.isPending) {
    return (
      <div>
        <Skeleton className="h-8 w-48" />
        <Skeleton className="mt-4 h-24 w-full rounded-2xl" />
        <Skeleton className="mt-4 h-32 w-full rounded-2xl" />
        <p className="mt-6 text-base text-secondary">
          Loading
        </p>
      </div>
    )
  }

  if (detail.isError || !detail.data) {
    return (
      <div className="pb-6">
        <h1 className="text-xl font-semibold tracking-tight text-ink">
          Course not found
        </h1>
        <p className="mt-2 text-base text-secondary">
          This course may no longer be in your list
        </p>
      </div>
    )
  }

  const { course, progress, sessions } = detail.data
  const now = new Date()
  const live = sessions.filter((s) => s.status === 'live')
  const past = sessions
    .filter((s) => s.status !== 'live' && isPastSession(s, now))
    .sort((a, b) => pastKey(b) - pastKey(a) || b.seq - a.seq)
  const upcoming = sessions
    .filter((s) => s.status !== 'live' && !isPastSession(s, now))
    .sort((a, b) => upcomingKey(a) - upcomingKey(b) || a.seq - b.seq)

  return (
    <div className="pb-6">
      <Link to="/student" className="-ml-1 flex min-h-touch w-fit items-center gap-1 rounded-md text-base text-secondary transition-colors hover:text-ink">
        <BackIcon />
        <span>Back</span>
      </Link>
      <h1 className="mt-1 text-xl font-semibold tracking-tight text-ink">{course.course_name}</h1>
      {course.teacher_name ? (
        <p className="mt-1 text-base text-secondary">
          Teacher {course.teacher_name}
        </p>
      ) : null}
      <p className="num mt-0.5 text-sub text-secondary">
        {formatDate(course.starts_on)} – {formatDate(course.ends_on)}
      </p>
      {course.detail ? (
        <p className="mt-2 text-base text-body">{course.detail}</p>
      ) : null}

      <section
        aria-label="Progress"
        className="mt-6 rounded-2xl border border-line bg-surface px-5 py-5 shadow-card"
      >
        <div className="flex items-baseline justify-between gap-3">
          <p className="text-sub font-medium text-secondary">Attended</p>
          <p className="num text-sub text-secondary">
            {progress.attended}/{progress.held}
          </p>
        </div>
        <div className="mt-2.5">
          <ProgressBar value={progress.attended} max={progress.held} label="Attended" />
        </div>
        <p className="mt-3 text-base text-body">
          <span className="num font-semibold text-ink">{progress.attended} of {progress.held}</span> classes attended
        </p>
        <div className="mt-4 grid grid-cols-2 gap-3 border-t border-line pt-4">
          <div>
            <p className="num text-xl font-semibold tracking-tight text-ink">
              {formatPoints(progress.points_earned)}
            </p>
            <p className="mt-1 text-sub text-secondary">Points from this course</p>
          </div>
          <div>
            <p className="num text-xl font-semibold tracking-tight text-ink">{progress.upcoming}</p>
            <p className="mt-1 text-sub text-secondary">Remaining</p>
          </div>
        </div>
      </section>

      {live.length > 0 ? (
        <ul className="mt-6 space-y-3">
          {live.map((row) => (
            <SessionCard
              key={row.session_id}
              eyebrow="Happening now"
              sessionName={row.session_name}
              startsAt={row.starts_at}
              points={row.points}
              status={row.status}
              checkedIn={row.checked_in}
              pointsEarned={row.points_earned}
            />
          ))}
        </ul>
      ) : null}

      {past.length > 0 ? (
        <section aria-label="Past" className="mt-8">
          <h2 className="text-base font-semibold text-secondary">
            Past
          </h2>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {past.map((row, i) => (
              <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                <SessionRow
                  title={row.session_name}
                  when={row.starts_at ? formatDateTime(row.starts_at) : ''}
                  right={
                    row.checked_in
                      ? `Checked in${row.points_earned > 0 ? ' +' + formatPoints(row.points_earned) : ''}`
                      : row.status === 'cancelled'
                        ? 'Cancelled'
                        : 'Absent'
                  }
                />
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {upcoming.length > 0 ? (
        <section aria-label="Upcoming" className="mt-8">
          <h2 className="text-base font-semibold text-secondary">
            Upcoming
          </h2>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {upcoming.map((row, i) => (
              <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                <SessionRow
                  title={row.session_name}
                  when={row.starts_at ? formatDateTime(row.starts_at) : ''}
                  right={`${row.points} points`}
                />
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

function isPastSession(row: StudentCourseSession, now: Date): boolean {
  if (row.status === 'closed' || row.status === 'cancelled') return true
  return row.starts_at !== undefined && new Date(row.starts_at).getTime() <= now.getTime()
}

function pastKey(row: StudentCourseSession): number {
  return row.starts_at ? new Date(row.starts_at).getTime() : 0
}

function upcomingKey(row: StudentCourseSession): number {
  return row.starts_at ? new Date(row.starts_at).getTime() : Number.POSITIVE_INFINITY
}

function SessionRow({ title, when, right }: { title: string; when: string; right: string }) {
  return (
    <div className="flex items-center gap-3 px-4 py-3.5">
      <div className="min-w-0 flex-1">
        <p className="truncate text-base text-body">{title}</p>
        {when ? (
          <p className="mt-0.5 truncate text-sub text-secondary">
            {when}
          </p>
        ) : null}
      </div>
      <span className="num shrink-0 text-sub text-secondary">
        {right}
      </span>
    </div>
  )
}

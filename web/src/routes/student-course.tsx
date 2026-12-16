import { Link, useParams } from 'react-router-dom'
import { formatDate, formatDateTime, formatPoints } from '../shared/format'
import type { StudentCourseSession } from '../shared/api/types'
import { useStudentCourseDetail } from '../shared/student-data'
import { ProblemError } from '../shared/api/client'
import { studentProblemCopy } from '../shared/student-copy'
import { studentIdParam } from '../shared/student-intent'
import { SessionCard, useClassChoice } from '../shared/session-card'
import { BackIcon, ProgressBar, Skeleton } from '../shared/ui/student'

// One enrolled course, whole term: who teaches it, how much of it the
// student has actually attended (counted by the server, rendered here),
// what is happening now, what was attended or missed, and what is left.
// Reached from a course group on Home; the tab bar stays, with the
// classes tab lit (StudentTabs).
export function StudentCourseRoute() {
  const params = useParams()
  const courseId = studentIdParam(params.courseId)
  const detail = useStudentCourseDetail(courseId)

  const live = detail.data?.sessions.filter(s => s.status === 'live')
    .sort((a, b) => Number(a.checked_in) - Number(b.checked_in)) ?? []
  const choice = useClassChoice(live.filter(s => !s.checked_in).length)
  const back = <Link viewTransition className="inline-flex min-h-touch items-center gap-1 text-tealdeep" to="/student"><BackIcon /> Back to classes</Link>
  if (!courseId) return <div>{back}<h1 className="text-xl">Invalid course link</h1><p>Open the course from your classes.</p></div>

  if (detail.isPending || (detail.error instanceof ProblemError && detail.error.problem.status === 401)) {
    return (
      <div>
        {back}
        <Skeleton className="h-8 w-48" />
        <Skeleton className="mt-4 h-24 w-full rounded-2xl" />
        <Skeleton className="mt-4 h-32 w-full rounded-2xl" />
        <p role="status" className="mt-6 text-base text-secondary">
          Loading course…
        </p>
      </div>
    )
  }

  if (detail.isError || !detail.data) {
    const missing = detail.error instanceof ProblemError && detail.error.problem.status === 404
    return (
      <div className="pb-6">
        {back}
        <h1 className="text-xl font-semibold text-ink">{missing ? 'Course not found' : 'Couldn’t load this course'}</h1>
        <p role="alert" className="mt-2 text-base text-secondary">
          {missing ? 'Check your class list or ask at the office about enrolment.'
            : studentProblemCopy(detail.error, 'Check your connection and try again.')}
        </p>
        {!missing && <button className="student-secondary w-full" onClick={() => void detail.refetch()}>Try again</button>}
      </div>
    )
  }

  const { course, progress, sessions } = detail.data
  const now = new Date()
  const past = sessions
    .filter((s) => s.status !== 'live' && isPastSession(s, now))
    .sort((a, b) => pastKey(b) - pastKey(a) || b.seq - a.seq)
  const upcoming = sessions
    .filter((s) => s.status !== 'live' && !isPastSession(s, now))
    .sort((a, b) => upcomingKey(a) - upcomingKey(b) || a.seq - b.seq)

  return (
    <div className="pb-6">
      {back}
      <h1 className="mt-1 text-xl font-semibold tracking-tight text-ink"><span className="inline-block" style={{ viewTransitionName: `course-${courseId}` }}>{course.course_name}</span></h1>
      {course.teacher_name ? (
        <p className="mt-1 text-base text-secondary">
          {course.teacher_name}
        </p>
      ) : null}
      <p className="mt-0.5 text-base text-secondary">
        {formatDate(course.starts_on)} – {formatDate(course.ends_on)}
      </p>
      {course.detail ? (
        <p className="mt-2 text-base text-body">{course.detail}</p>
      ) : null}

      {choice && <p className="mt-4 text-secondary">Choose your class to check in.</p>}
      {live.length > 0 && (
        <ul className="mt-4 space-y-3">
          {live.map(row => <SessionCard key={row.session_id} row={row} choice={choice} courseName={course.course_name} />)}
        </ul>
      )}

      <section
        aria-label="Progress"
        className="mt-6 rounded-2xl border border-line bg-surface px-5 py-5 shadow-card"
      >
        <div className="flex items-baseline justify-between gap-3">
          <p className="text-md font-semibold text-ink">Classes attended</p>
          <p className="text-md font-semibold tabular-nums text-tealdeep">
            {progress.attended}/{progress.held}
          </p>
        </div>
        <div className="mt-2.5">
          <ProgressBar value={progress.attended} max={progress.held} label="Attended" />
        </div>
        <div className="mt-4 grid grid-cols-2 gap-3 border-t border-line pt-4">
          <div>
            <p className="tabular-nums text-xl font-semibold tracking-tight text-ink">
              {formatPoints(progress.points_earned)}
            </p>
            <p className="mt-1 text-sub text-secondary">Points earned</p>
          </div>
          <div>
            <p className="tabular-nums text-xl font-semibold tracking-tight text-ink">{progress.upcoming}</p>
            <p className="mt-1 text-sub text-secondary">Classes left</p>
          </div>
        </div>
      </section>

      {!sessions.length && <p className="mt-6">No classes scheduled yet. Ask your teacher about the first class.</p>}
      {past.length > 0 ? (
        <section aria-label="Past" className="mt-8">
          <h2 className="text-lg font-semibold text-ink">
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
                      ? `Checked in${row.points_earned > 0 ? ' +' + formatPoints(row.points_earned) + ' points' : ' · 0 points'}`
                      : row.status === 'cancelled'
                        ? 'Cancelled'
                        : row.status === 'closed' ? 'Check-in ended · No check-in recorded' : 'Check-in isn’t open. Ask your teacher.'
                  }
                />
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {upcoming.length > 0 ? (
        <section aria-label="Upcoming" className="mt-8">
          <h2 className="text-lg font-semibold text-ink">
            Upcoming
          </h2>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {upcoming.map((row, i) => (
              <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                <SessionRow
                  title={row.session_name}
                  when={row.starts_at ? formatDateTime(row.starts_at) : ''}
                  right={row.checked_in ? 'Checked in' : 'Check-in hasn’t opened'}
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
        <p className="text-base font-medium text-ink">{title}</p>
        {when ? (
          <p className="mt-0.5 text-sub text-secondary">
            {when}
          </p>
        ) : null}
      </div>
      <span className="max-w-[45%] text-right text-base tabular-nums text-secondary">
        {right}
      </span>
    </div>
  )
}

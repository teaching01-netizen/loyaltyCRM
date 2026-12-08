import { useParams } from 'react-router-dom'
import { formatPoints } from '../shared/format'
import type { StudentCourseSession } from '../shared/api/types'
import { problemInThai } from '../shared/student-copy'
import { useStudentCourseDetail, useStudentData, type StudentSurface } from '../shared/student-data'
import { CheckBadge, ErrorBanner, LivePill, PrimaryButton, Skeleton } from '../shared/ui/student'

const SURFACE: StudentSurface = {
  base: '/student',
  profilePath: '/student/bag',
  signedIn: true,
  catalogue: false,
  bag: false,
}

// One enrolled course, whole term: who teaches it, how much of it the
// student has actually attended (counted by the server, rendered here),
// what is happening now, what was attended or missed, and what is left.
// Reached from a course group on Home; the tab bar stays, with the
// classes tab lit (StudentTabs).
export function StudentCourseRoute() {
  const params = useParams()
  const courseId = Number(params.courseId)
  const detail = useStudentCourseDetail(courseId)
  const { checkInClass } = useStudentData(SURFACE)

  if (detail.isPending) {
    return (
      <div>
        <Skeleton className="h-8 w-48" />
        <Skeleton className="mt-4 h-24 w-full rounded-2xl" />
        <Skeleton className="mt-4 h-32 w-full rounded-2xl" />
        <p lang="th" className="mt-6 text-base text-muted">
          กำลังโหลด
        </p>
      </div>
    )
  }

  if (detail.isError || !detail.data) {
    return (
      <div className="pb-6">
        <h1 lang="th" className="text-xl font-semibold tracking-tight text-ink">
          ไม่พบคอร์สนี้
        </h1>
        <p lang="th" className="mt-2 text-base text-muted">
          คอร์สนี้อาจไม่ได้อยู่ในรายการของคุณแล้ว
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
  const error = checkInClass.error ? problemInThai(checkInClass.error, 'ทำต่อไม่ได้ ลองอีกครั้ง') : null

  return (
    <div className="pb-6">
      <h1 className="text-xl font-semibold tracking-tight text-ink">{course.course_name}</h1>
      {course.teacher_name ? (
        <p lang="th" className="mt-1 text-sub text-muted">
          ครู {course.teacher_name}
        </p>
      ) : null}
      <p className="num mt-0.5 text-sub text-muted">
        {formatThaiDate(course.starts_on)} – {formatThaiDate(course.ends_on)}
      </p>
      {course.detail ? (
        <p className="mt-2 text-base text-body">{course.detail}</p>
      ) : null}

      <section
        aria-label="ความคืบหน้า"
        className="mt-6 rounded-2xl border border-line bg-surface px-5 py-5 shadow-[0_1px_3px_rgb(0_0_0/0.05)]"
      >
        <div className="grid grid-cols-3 gap-3 text-center">
          <div>
            <p className="num text-2xl font-semibold tracking-tight text-ink">
              {progress.attended}/{progress.held}
            </p>
            <p lang="th" className="mt-1 text-sub text-muted">
              เข้าเรียนแล้ว
            </p>
          </div>
          <div>
            <p className="num text-2xl font-semibold tracking-tight text-ink">
              {formatPoints(progress.points_earned)}
            </p>
            <p lang="th" className="mt-1 text-sub text-muted">
              คะแนนจากคอร์สนี้
            </p>
          </div>
          <div>
            <p className="num text-2xl font-semibold tracking-tight text-ink">{progress.upcoming}</p>
            <p lang="th" className="mt-1 text-sub text-muted">
              เหลืออีก
            </p>
          </div>
        </div>
      </section>

      {error ? (
        <div className="mt-4">
          <ErrorBanner message={error} />
        </div>
      ) : null}

      {live.map((row) => (
        <div key={row.session_id} className="mt-6">
          <LiveSessionCard
            row={row}
            busy={checkInClass.isPending && checkInClass.variables === row.session_id}
            onCheckIn={(id) =>
              checkInClass.mutate(id, {
                onSuccess: () => {
                  void detail.refetch()
                },
              })
            }
          />
        </div>
      ))}

      {past.length > 0 ? (
        <section aria-label="ที่ผ่านมา" className="mt-8">
          <h2 lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            ที่ผ่านมา
          </h2>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {past.map((row, i) => (
              <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                <SessionRow
                  title={row.session_name}
                  when={row.starts_at ? formatThaiDateTime(row.starts_at) : ''}
                  right={
                    row.checked_in
                      ? `เช็คอินแล้ว${row.points_earned > 0 ? ' +' + formatPoints(row.points_earned) : ''}`
                      : row.status === 'cancelled'
                        ? 'ยกเลิก'
                        : 'ไม่ได้เข้าเรียน'
                  }
                />
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {upcoming.length > 0 ? (
        <section aria-label="ที่กำลังจะถึง" className="mt-8">
          <h2 lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            ที่กำลังจะถึง
          </h2>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {upcoming.map((row, i) => (
              <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                <SessionRow
                  title={row.session_name}
                  when={row.starts_at ? formatThaiDateTime(row.starts_at) : ''}
                  right={`${row.points} คะแนน`}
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
          <p lang="th" className="mt-0.5 truncate text-sub text-muted">
            {when}
          </p>
        ) : null}
      </div>
      <span lang="th" className="num shrink-0 text-sub text-muted">
        {right}
      </span>
    </div>
  )
}

function LiveSessionCard({
  row,
  busy,
  onCheckIn,
}: {
  row: StudentCourseSession
  busy: boolean
  onCheckIn: (sessionId: number) => void
}) {
  return (
    <div className="rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.05)]">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            เข้าเรียนตอนนี้
          </p>
          <p className="mt-1 truncate text-base text-body">
            {row.session_name}
            {row.starts_at ? ' · ' + formatThaiTime(row.starts_at) : ''}
          </p>
        </div>
        <LivePill />
      </div>
      <div className="mt-3">
        <p className="text-sub text-muted">
          <span lang="th">รับ</span> <span className="num font-medium text-ink">{row.points}</span>{' '}
          <span lang="th">คะแนน</span>
        </p>
      </div>
      <div className="mt-4">
        {row.checked_in ? (
          <div className="flex items-center gap-2.5 rounded-xl bg-subtle px-4 py-3">
            <CheckBadge size={28} />
            <span lang="th" className="text-base font-medium text-ink">
              เช็คอินแล้ว
            </span>
          </div>
        ) : row.can_check_in ? (
          <PrimaryButton
            type="button"
            onClick={() => onCheckIn(row.session_id)}
            disabled={busy}
            pending={busy}
            pendingLabel="กำลังเช็คอิน"
          >
            <span lang="th">เช็คอิน</span>
          </PrimaryButton>
        ) : (
          <p lang="th" className="rounded-xl bg-subtle px-4 py-3 text-center text-base text-muted">
            ยังไม่เปิด
          </p>
        )}
      </div>
    </div>
  )
}

function formatThaiTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString('th-TH', { hour: '2-digit', minute: '2-digit' })
}

function formatThaiDateTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const day = new Intl.DateTimeFormat('th-TH', {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
  }).format(date)
  return day + ' · ' + formatThaiTime(value)
}

function formatThaiDate(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return new Intl.DateTimeFormat('th-TH', {
    day: 'numeric',
    month: 'short',
    year: '2-digit',
  }).format(date)
}
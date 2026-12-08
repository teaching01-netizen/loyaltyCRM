import { Link, useNavigate } from 'react-router-dom'
import { post } from '../shared/api/client'
import { formatPoints } from '../shared/format'
import type { StudentClass } from '../shared/api/types'
import { problemInThai } from '../shared/student-copy'
import { useStudentData, type StudentSurface } from '../shared/student-data'
import {
  Avatar,
  CheckBadge,
  ErrorBanner,
  LivePill,
  PrimaryButton,
  Skeleton,
  StudentShell,
  StudentTabs,
} from '../shared/ui/student'

// The signed-in student's own page. It exists for the visit a student makes at
// home, so the one loud thing is the class they can walk into now.
const HOME_SURFACE: StudentSurface = {
  base: '/student',
  profilePath: '/student/bag',
  signedIn: true,
  catalogue: false,
  bag: false,
}

export function StudentHomeRoute() {
  const navigate = useNavigate()
  const { home, checkInClass } = useStudentData(HOME_SURFACE)

  if (home.isPending) {
    return (
      <StudentShell>
        <div className="flex items-center gap-3 pt-2">
          <Skeleton className="h-11 w-11 rounded-full" />
          <div className="flex-1 space-y-2">
            <Skeleton className="h-5 w-32" />
            <Skeleton className="h-4 w-20" />
          </div>
        </div>
        <Skeleton className="mt-8 h-32 w-full rounded-2xl" />
        <Skeleton className="mt-4 h-24 w-full rounded-2xl" />
        <p lang="th" className="mt-6 text-base text-muted">
          กำลังโหลด
        </p>
      </StudentShell>
    )
  }

  if (home.isError || !home.data) return null

  const name = home.data.student.nickname || home.data.student.full_name
  const live = home.data.classes.filter((row) => row.status === 'live')
  const later = home.data.classes.filter((row) => row.status !== 'live')
  const error = checkInClass.error ? problemInThai(checkInClass.error, 'ทำต่อไม่ได้ ลองอีกครั้ง') : null

  return (
    <StudentShell tabs>
      <header className="flex items-center gap-3 pt-2">
        <Avatar name={name} />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-xl font-semibold tracking-tight text-ink">{name}</h1>
          <p className="num mt-0.5 text-sub text-muted">{home.data.student.wcode}</p>
        </div>
        <button
          type="button"
          onClick={() => {
            void post('/student/logout').then(() => navigate('/student/login', { replace: true }))
          }}
          className="flex min-h-[44px] shrink-0 items-center rounded-md px-2 text-base text-muted transition-colors hover:text-ink"
        >
          <span lang="th">ออก</span>
        </button>
      </header>

      <section aria-label="คะแนน" className="mt-7 rounded-2xl border border-line bg-surface px-5 py-5 shadow-[0_1px_3px_rgb(0_0_0/0.05)]">
        <div className="flex items-end justify-between gap-4">
          <div>
            <p lang="th" className="text-sub font-medium text-muted">
              คะแนนที่มี
            </p>
            <p className="num mt-1 text-[44px] font-semibold leading-none tracking-tight text-ink">
              {formatPoints(home.data.student.balance)}
              <span lang="th" className="ml-2 font-sans text-base font-normal text-muted">
                คะแนน
              </span>
            </p>
          </div>
          <Link
            to="/student/rewards"
            className="flex h-10 shrink-0 items-center rounded-lg border border-line px-3.5 text-base font-medium text-ink transition-colors hover:border-muted"
          >
            <span lang="th">แลกรางวัล</span>
          </Link>
        </div>
      </section>

      {error ? (
        <div className="mt-4">
          <ErrorBanner message={error} />
        </div>
      ) : null}

      {live.length === 0 && later.length === 0 ? (
        <div className="mt-10 flex flex-col items-center px-4 py-10 text-center">
          <span aria-hidden="true" className="flex h-14 w-14 items-center justify-center rounded-full bg-subtle text-muted">
            <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
              <circle cx="12" cy="12" r="9" />
              <path d="M12 7v5l3 2" />
            </svg>
          </span>
          <p lang="th" className="mt-4 text-md font-medium text-ink">
            วันนี้ยังไม่มีคลาส
          </p>
          <p lang="th" className="mt-1.5 text-base text-muted">
            คลาสที่ครูเปิดอยู่จะขึ้นที่นี่
          </p>
        </div>
      ) : null}

      {live.length > 0 ? (
        <section aria-label="คลาสที่เปิดอยู่" className={later.length === 0 ? 'mt-8 pb-6' : 'mt-8'}>
          <h2 lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            เข้าเรียนตอนนี้
          </h2>
          <ul className="mt-3 space-y-3">
            {live.map((row) => (
              <ClassCard key={row.session_id} row={row} onCheckIn={(id) => checkInClass.mutate(id)} busy={checkInClass.isPending && checkInClass.variables === row.session_id} />
            ))}
          </ul>
        </section>
      ) : null}

      {later.length > 0 ? (
        <section aria-label="คลาสถัดไป" className="mt-8 pb-6">
          <h2 lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            คลาสถัดไป
          </h2>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {later.map((row, i) => (
              <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                <div className="flex items-center gap-3 px-4 py-3.5">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-base text-body">{row.course_name}</p>
                    <p lang="th" className="mt-0.5 truncate text-sub text-muted">
                      {row.session_name}
                      {row.starts_at ? ` · ${formatThaiTime(row.starts_at)}` : ''}
                    </p>
                  </div>
                  <span className="num shrink-0 text-sub text-muted">{row.points} คะแนน</span>
                </div>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      <StudentTabs />
    </StudentShell>
  )
}

function formatThaiTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString('th-TH', { hour: '2-digit', minute: '2-digit' })
}

function ClassCard({
  row,
  onCheckIn,
  busy,
}: {
  row: StudentClass
  onCheckIn: (sessionId: number) => void
  busy: boolean
}) {
  return (
    <li className="rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.05)]">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="truncate text-md font-semibold text-ink">{row.course_name}</p>
          <p lang="th" className="mt-1 text-sub text-muted">
            {row.session_name}
          </p>
        </div>
        <LivePill />
      </div>

      <div className="mt-3 flex items-center justify-between">
        <p className="text-sub text-muted">
          <span lang="th">รับ</span> <span className="num font-medium text-ink">{row.points}</span>{' '}
          <span lang="th">คะแนน</span>
        </p>
        {row.checked_in ? (
          <p className="num text-sub text-muted">
            {row.points_earned > 0 ? `+${formatPoints(row.points_earned)}` : ''}
          </p>
        ) : null}
      </div>

      <div className="mt-4">
        {row.checked_in ? (
          <div className="flex items-center gap-2.5 rounded-xl bg-subtle px-4 py-3">
            <CheckBadge size={28} />
            <span lang="th" className="text-base font-medium text-ink">
              เช็คอินแล้ว
            </span>
            {busy ? (
              <span lang="th" className="text-sub text-muted">
                กำลังบันทึก…
              </span>
            ) : null}
          </div>
        ) : row.can_check_in ? (
          <PrimaryButton type="button" onClick={() => onCheckIn(row.session_id)} disabled={busy} pending={busy} pendingLabel="กำลังเช็คอิน">
            <span lang="th">เช็คอิน</span>
          </PrimaryButton>
        ) : (
          <p lang="th" className="rounded-xl bg-subtle px-4 py-3 text-center text-base text-muted">
            ยังไม่เปิด
          </p>
        )}
      </div>
    </li>
  )
}

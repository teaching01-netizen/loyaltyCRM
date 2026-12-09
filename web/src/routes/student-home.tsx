import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { post } from '../shared/api/client'
import { formatPoints } from '../shared/format'
import type { StudentClass } from '../shared/api/types'
import { useQueryClient } from '@tanstack/react-query'
import {
  prefetchStudentCatalogue,
  prefetchStudentCourse,
  useStudentData,
  useStudentTabPrefetch,
  type StudentSurface,
} from '../shared/student-data'
import { QrScanner } from '../shared/ui/qr-scanner'
import {
  Avatar,
  CalendarSpot,
  CameraIcon,
  CheckBadge,
  LivePill,
  PrimaryButton,
  BalanceNumber,
  Skeleton,
} from '../shared/ui/student'

// The signed-in student's own page. It exists for the visit a student makes at
// home, so the one loud thing is the class they can walk into now. With
// several courses enrolled, Home is layered (multi-course spec D1/D2/D7):
// a Today section first — live check-in cards, today's finished classes,
// today's still-waiting classes — then the remaining sessions grouped by
// course. A session renders in exactly one place; Today wins. Grouping is
// client-side only: eligibility and check-in stay server-decided, and the
// payload order (live first, then starts_at) is preserved within groups.
const HOME_SURFACE: StudentSurface = {
  base: '/student',
  profilePath: '/student/bag',
  signedIn: true,
  catalogue: false,
  bag: false,
  homePoll: true,
}

const COURSE_PREVIEW = 3

export function StudentHomeRoute() {
  const navigate = useNavigate()
  const { home } = useStudentData(HOME_SURFACE)
  const queryClient = useQueryClient()
  // Once this snapshot lands, warm rewards+bag in idle time so the other
  // two tabs answer instantly (see student-data.ts).
  useStudentTabPrefetch(home.data !== undefined)
  const [expandedCourses, setExpandedCourses] = useState<ReadonlySet<number>>(new Set())

  if (home.isPending) {
    return (
      <div>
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
      </div>
    )
  }

  if (home.isError || !home.data) return null

  const name = home.data.student.nickname || home.data.student.full_name
  const classes = home.data.classes

  const liveNow = classes.filter((row) => row.status === 'live' && !row.checked_in)
  const doneToday = classes.filter(
    (row) =>
      row.checked_in &&
      (row.status === 'live' ||
        (row.status === 'scheduled' && row.starts_at !== undefined && isLocalToday(row.starts_at))),
  )
  const todayWaiting = classes.filter(
    (row) =>
      !row.checked_in &&
      row.status === 'scheduled' &&
      row.starts_at !== undefined &&
      isLocalToday(row.starts_at),
  )
  const todayIds = new Set(
    [...liveNow, ...doneToday, ...todayWaiting].map((row) => row.session_id),
  )
  const future = classes.filter((row) => !todayIds.has(row.session_id))

  const groups: { courseId: number; courseName: string; rows: StudentClass[] }[] = []
  for (const row of future) {
    let group = groups.find((g) => g.courseId === row.course_id)
    if (!group) {
      group = { courseId: row.course_id, courseName: row.course_name, rows: [] }
      groups.push(group)
    }
    group.rows.push(row)
  }

  const card = (row: StudentClass) => <ClassCard key={row.session_id} row={row} />

  const toggleCourse = (courseId: number) =>
    setExpandedCourses((prev) => {
      const next = new Set(prev)
      if (next.has(courseId)) next.delete(courseId)
      else next.add(courseId)
      return next
    })

  return (
    <div>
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
            <p className="mt-1 text-[44px] font-semibold leading-none tracking-tight text-ink">
              <BalanceNumber value={home.data.student.balance} />
              <span lang="th" className="ml-2 font-sans text-base font-normal text-muted">
                คะแนน
              </span>
            </p>
          </div>
          <Link
            to="/student/rewards"
            onPointerDown={() => prefetchStudentCatalogue(queryClient)}
            className="flex h-10 shrink-0 items-center rounded-lg border border-line px-3.5 text-base font-medium text-ink transition-colors hover:border-muted"
          >
            <span lang="th">แลกรางวัล</span>
          </Link>
        </div>
      </section>

      {classes.length === 0 ? (
        <div className="mt-10 flex flex-col items-center px-4 py-10 text-center">
          <CalendarSpot className="h-24 w-auto" />
          <p lang="th" className="mt-4 text-md font-medium text-ink">
            วันนี้ยังไม่มีคลาส
          </p>
          <p lang="th" className="mt-1.5 text-base text-muted">
            คลาสที่ครูเปิดอยู่จะขึ้นที่นี่
          </p>
        </div>
      ) : null}

      {todayIds.size > 0 ? (
        <section aria-label="วันนี้" className={groups.length === 0 ? 'mt-8 pb-6' : 'mt-8'}>
          <h2 lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            วันนี้
          </h2>
          <ul className="mt-3 space-y-3">
            {liveNow.map(card)}
            {doneToday.map(card)}
            {todayWaiting.map(card)}
          </ul>
        </section>
      ) : classes.length > 0 ? (
        <p lang="th" className="mt-8 text-sub text-muted">
          วันนี้ไม่มีคลาส
        </p>
      ) : null}

      {groups.map((group, gi) => {
        const open = expandedCourses.has(group.courseId)
        const visible = open ? group.rows : group.rows.slice(0, COURSE_PREVIEW)
        return (
          <section
            key={group.courseId}
            aria-label={group.courseName}
            className={gi === groups.length - 1 ? 'mt-8 pb-6' : 'mt-8'}
          >
            <div className="flex items-center justify-between gap-3">
              <h2 lang="th" className="min-w-0 truncate text-sub font-semibold uppercase tracking-wide text-muted">
                {group.courseName}
              </h2>
              <Link
                to={`/student/courses/${group.courseId}`}
                onPointerDown={() => prefetchStudentCourse(queryClient, group.courseId)}
                aria-label={`ดูรายละเอียด ${group.courseName}`}
                className="flex min-h-[44px] shrink-0 items-center text-sub font-medium text-muted transition-colors hover:text-ink"
              >
                <span lang="th">รายละเอียดคอร์ส</span>
              </Link>
            </div>
            <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
              {visible.map((row, i) => (
                <li key={row.session_id} className={i > 0 ? 'border-t border-line' : ''}>
                  <div className="flex items-center gap-3 px-4 py-3.5">
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-base text-body">{row.session_name}</p>
                      {row.starts_at || row.checked_in ? (
                        <p lang="th" className="mt-0.5 truncate text-sub text-muted">
                          {row.starts_at ? formatThaiDateTime(row.starts_at) : ''}
                          {row.starts_at && row.checked_in ? ' · ' : ''}
                          {row.checked_in ? 'เช็คอินแล้ว' : ''}
                        </p>
                      ) : null}
                    </div>
                    <span className="num shrink-0 text-sub text-muted">{row.points} คะแนน</span>
                  </div>
                </li>
              ))}
            </ul>
            {group.rows.length > COURSE_PREVIEW ? (
              <button
                type="button"
                aria-expanded={open}
                onClick={() => toggleCourse(group.courseId)}
                className="mt-2 min-h-[44px] px-1 text-base font-medium text-muted transition-colors hover:text-ink"
              >
                <span lang="th">{open ? 'แสดงน้อยลง' : 'ดูทั้งหมดในคอร์สนี้'}</span>
              </button>
            ) : null}
          </section>
        )
      })}
    </div>
  )
}

function isLocalToday(value: string): boolean {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return false
  const now = new Date()
  return (
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate()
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

function ClassCard({ row }: { row: StudentClass }) {
  const navigate = useNavigate()
  const [scanning, setScanning] = useState(false)
  return (
    <li className="rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.05)]">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="line-clamp-2 text-md font-semibold text-ink">{row.course_name}</p>
          <p lang="th" className="mt-1 text-sub text-muted">
            {row.session_name}
            {row.starts_at ? ' · ' + formatThaiTime(row.starts_at) : ''}
          </p>
        </div>
        {row.status === 'live' ? <LivePill /> : null}
      </div>

      <div className="mt-3 flex items-center justify-between">
        <p className="text-sub text-muted">
          <span lang="th">รับ</span> <span className="num font-medium text-ink">{row.points}</span>{' '}
          <span lang="th">คะแนน</span>
        </p>
        {row.checked_in ? (
          <p className="num text-sub text-muted">
            {row.points_earned > 0 ? '+' + formatPoints(row.points_earned) : ''}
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
          </div>
        ) : row.status === 'live' ? (
          <PrimaryButton type="button" onClick={() => setScanning(true)}>
            <CameraIcon />
            <span lang="th">สแกนเพื่อเช็คอิน</span>
          </PrimaryButton>
        ) : (
          <p lang="th" className="rounded-xl bg-subtle px-4 py-3 text-center text-base text-muted">
            ยังไม่เปิด
          </p>
        )}
      </div>

      <QrScanner
        open={scanning}
        onClose={() => setScanning(false)}
        onScanned={(token) => {
          setScanning(false)
          navigate(`/checkin/${encodeURIComponent(token)}`)
        }}
      />
    </li>
  )
}

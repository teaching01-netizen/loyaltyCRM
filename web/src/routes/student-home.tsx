import { Link } from 'react-router-dom'

import { formatPoints, plural } from '../shared/format'
import type { StudentClass, StudentHomeCourse, StudentReward } from '../shared/api/types'
import { useQueryClient } from '@tanstack/react-query'
import { ProgressBar } from '../shared/ui/student'
import {
  prefetchStudentCatalogue,
  prefetchStudentCourse,
  useStudentHomeInterest,
  useStudentPocket,
  useStudentTabPrefetch,
} from '../shared/student-data'
import { PocketGate } from '../shared/student-panels'
import { BalanceNumber, CalendarSpot } from '../shared/ui/student'

// Signed-in student Home, minimal course-first (v3 spec, 2026-12-11): one
// alphabetical list of the student's courses, each row a name, its
// numbered class cells, and "Class N of M". There is deliberately no
// live state here: status arrives by 20s poll, the teacher's QR shows
// for seconds, and class dates often do not exist in the data — the
// sequence is the only truth, and the single teal ring marks the next
// class in it. Scanning lives in the frame top bar (always the same
// place) and on the course page. Balance lives in the slim points card
// above the list; detail belongs to the course page, one tap away.
export function StudentHomeRoute() {
  useStudentHomeInterest()
  const { home, catalogue, balance, nearestReward, perClassPoints } = useStudentPocket()
  const queryClient = useQueryClient()
  useStudentTabPrefetch(home.data !== undefined)

  const homeData = home.data
  const name = homeData?.student.nickname || homeData?.student.full_name || ''
  const classes = homeData?.classes ?? []
  const courses = homeData?.courses ?? deriveCourses(classes)

  const ordered = [...courses].sort(byName)

  // Points card state (one rule, mirroring the Rewards page): redeemable
  // now beats distance-to-next; distance names classes within five, else
  // points; at zero the first class's value is the encouraging fact.
  const redeemable = (catalogue.data?.rewards ?? []).filter((r) => !r.redeemed && r.points <= balance)
  const pointsLine = pointsStatusLine(balance, redeemable, nearestReward, perClassPoints)
  const pointsLabel =
    formatPoints(balance) + ' points.' + (pointsLine ? ' ' + pointsLine + '.' : '') + ' View rewards.'

  const hour = new Date().getHours()
  const greeting = hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening'
  const todayLabel = new Date().toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' })

  return (
    <PocketGate needs={['home']} loading="Loading" failed="Home couldn't load">
    <div>
      <header className="pt-1">
        <h1 className="truncate text-xl font-semibold tracking-tight text-ink">{greeting}{name ? ', ' + name : ''}</h1>
        <p className="mt-1 text-md text-secondary">{todayLabel}</p>
      </header>

      <Link
        to="/student/rewards"
        onPointerDown={() => prefetchStudentCatalogue(queryClient)}
        aria-label={pointsLabel}
        className="group mt-5 block rounded-2xl border border-line bg-surface p-4 shadow-card transition-colors active:bg-subtle"
      >
        <span className="flex items-center justify-between gap-3">
          <span className="text-2xl font-semibold leading-none tracking-tight text-ink">
            <BalanceNumber value={balance} />
            <span className="ml-2 align-baseline font-sans text-md font-normal text-secondary">points</span>
          </span>
          <span aria-hidden="true" className="shrink-0 text-secondary transition-transform duration-140 ease-spring group-active:translate-x-0.5">›</span>
        </span>
        {redeemable.length === 0 && nearestReward && balance > 0 ? (
          <span className="mt-3 block">
            <ProgressBar value={balance} max={nearestReward.points} label={nearestReward.name} />
          </span>
        ) : null}
        <span className={'mt-1.5 block text-md ' + (redeemable.length > 0 ? 'font-medium text-ink' : 'text-secondary')}>
          {pointsLine}
        </span>
      </Link>

      {courses.length === 0 ? (
        <div className="mt-10 flex flex-col items-center px-4 py-10 text-center">
          <CalendarSpot className="h-24 w-auto" />
          <p className="mt-4 text-lg font-medium text-ink">No classes yet</p>
          <p className="mt-1.5 text-md text-secondary">Your courses will appear here</p>
        </div>
      ) : (
        <section aria-labelledby="your-classes-heading" className="mt-8 pb-6">
          <h2 id="your-classes-heading" className="text-md font-semibold text-secondary">Your classes</h2>
          <ul className="mt-3 space-y-3">
            {ordered.map((course) => (
              <li key={course.course_id}>
                <CourseRow course={course} />
              </li>
            ))}
          </ul>
        </section>
      )}

    </div>
    </PocketGate>
  )
}

// CourseRow is one quiet line per course: name, its class-sequence dots,
// and where it sits in that sequence. The whole row opens the course.
function CourseRow({ course }: { course: StudentHomeCourse }) {
  const queryClient = useQueryClient()
  const finished = course.next === null
  return (
    <Link
      to={'/student/courses/' + course.course_id}
      onPointerDown={() => prefetchStudentCourse(queryClient, course.course_id)}
      aria-label={'View details for ' + course.course_name}
      className="group block min-h-touch rounded-2xl border border-line bg-surface px-4 py-3.5 shadow-card transition-colors active:bg-subtle"
    >
      <span className="flex items-center gap-3">
        <span className={`min-w-0 flex-1 truncate text-lg font-medium ${finished ? 'text-secondary' : 'text-ink'}`}>
          {course.course_name}
        </span>
        <span className="shrink-0 whitespace-nowrap text-md text-secondary">{classLabel(course)}</span>
        <span aria-hidden="true" className="shrink-0 text-secondary transition-transform duration-140 ease-spring group-active:translate-x-0.5">›</span>
      </span>
      <span className="mt-1.5 block">
        <AttendanceDots course={course} />
      </span>
    </Link>
  )
}
// AttendanceDots: one numbered cell per countable class, in sequence.
// The number IS the explanation — it matches the "Class N of M" label
// beside it. Filled ink = attended, ✕ = missed, hollow number = still
// to come, and the single teal ring = your next class (live or upcoming
// — Home does not distinguish them: live status is stale by the time a
// 20s poll lands, and the QR moment is the teacher's, not the app's).
// Above twenty classes a slim bar carries the counts instead.
// Decorative by role: the label carries the meaning in words.
function AttendanceDots({ course }: { course: StudentHomeCourse }) {
  const states = course.attendance ?? []
  if (states.length === 0) return null
  if (states.length > 20) {
    return (
      <span className="w-16 shrink-0 sm:w-24">
        <ProgressBar value={course.attended} max={course.held} label={'Attended in ' + course.course_name} />
      </span>
    )
  }
  const nextIdx = states.findIndex((s) => s.state === 'live' || s.state === 'upcoming')
  return (
    <span aria-hidden="true" className="flex shrink-0 flex-wrap items-center gap-1">
      {states.map((dot, i) => (
        <span
          key={dot.seq}
          data-attendance-dot={dot.state}
          className={[
            'flex h-[22px] w-[22px] items-center justify-center rounded-full border text-[10px] font-semibold leading-none',
            dot.state === 'attended' ? 'border-ink bg-ink text-surface' : '',
            dot.state === 'missed' ? 'border-line bg-surface text-muted' : '',
            i === nextIdx ? 'border-tealdeep bg-surface text-tealdeep' : '',
            dot.state === 'upcoming' && i !== nextIdx ? 'border-line bg-surface text-muted' : '',
          ].join(' ')}
        >
          {dot.state === 'missed' ? '✕' : dot.seq}
        </span>
      ))}
    </span>
  )
}
// classLabel is the sequence position in words: "Class 3 of 10", or
// "Finished" when nothing is left to come. A start time joins the label
// only when the data has one for today — detail, never structure.
function classLabel(course: StudentHomeCourse): string {
  const states = course.attendance ?? []
  if (states.length > 0) {
    const idx = states.findIndex((s) => s.state === 'upcoming' || s.state === 'live')
    if (idx === -1) return 'Finished'
    const base = 'Class ' + (idx + 1) + ' of ' + states.length
    return base
  }
  if (!course.next) return 'Finished'
  if (course.next.checked_in) return 'Checked in'
  return course.next.session_name
}

function byName(a: StudentHomeCourse, b: StudentHomeCourse): number {
  return a.course_name.localeCompare(b.course_name)
}

// pointsStatusLine is the one sentence under the balance: what can be
// redeemed now, else how far the nearest reward is (in classes within
// five, else points), else the honest fallback.
function pointsStatusLine(
  balance: number,
  redeemable: { name: string }[],
  nearest: StudentReward | null,
  perClass: number,
): string {
  if (redeemable.length === 1) return 'You can redeem ' + redeemable[0]!.name
  if (redeemable.length > 1) return redeemable.length + ' ' + plural(redeemable.length, 'reward') + ' you can redeem'
  if (balance === 0 && perClass > 0) return 'First class earns ' + formatPoints(perClass) + ' points'
  if (nearest) {
    const remaining = nearest.points - balance
    if (perClass > 0) {
      const classesAway = Math.ceil(remaining / perClass)
      if (classesAway <= 5) return classesAway + ' ' + plural(classesAway, 'class', 'classes') + ' to ' + nearest.name
    }
    return formatPoints(remaining) + ' more points to ' + nearest.name
  }
  return 'View rewards'
}

// Fallback for a cached Home payload from before the server sent course
// summaries: derive the minimum from classes rows (no dot states — the
// client cannot see past sessions, so it invents none).
function deriveCourses(classes: StudentClass[]): StudentHomeCourse[] {
  const byId = new Map<number, StudentHomeCourse>()
  for (const row of classes) {
    let course = byId.get(row.course_id)
    if (!course) {
      course = {
        course_id: row.course_id,
        course_name: row.course_name,
        teacher_name: '',
        starts_on: '',
        ends_on: '',
        attended: 0,
        held: 0,
        upcoming: 0,
        points_earned: 0,
        attendance: [],
        next: null,
      }
      byId.set(row.course_id, course)
    }
    if (row.checked_in) course.attended++
    course.points_earned += row.points_earned
    const cand = {
      session_id: row.session_id,
      seq: undefined,
      session_name: row.session_name,
      starts_at: row.starts_at,
      points: row.points,
      status: row.status,
      checked_in: row.checked_in,
    }
    if (
      course.next === null ||
      (cand.starts_at !== undefined &&
        (course.next.starts_at === undefined || new Date(cand.starts_at).getTime() < new Date(course.next.starts_at).getTime()))
    ) {
      course.next = cand
    }
  }
  return [...byId.values()]
}


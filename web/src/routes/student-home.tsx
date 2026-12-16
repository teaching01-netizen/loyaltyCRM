import { useRef, useState } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Link } from 'react-router-dom'

import { formatPoints, plural } from '../shared/format'
import type { StudentClass, StudentHomeCourse, StudentReward } from '../shared/api/types'
import { useQueryClient } from '@tanstack/react-query'
import {
  prefetchStudentCatalogue,
  prefetchStudentCourse,
  useStudentHomeInterest,
  useStudentPocket,
  useStudentTabPrefetch,
} from '../shared/student-data'
import { rewardDistance } from '../shared/student-copy'
import { SessionCard } from '../shared/session-card'
import { PocketGate } from '../shared/student-panels'
import { BalanceNumber, CalendarSpot, PassLines, ProgressBar, WarwickMark } from '../shared/ui/student'

export function StudentHomeRoute() {
  useStudentHomeInterest()
  const { home, catalogue, balance, nearestReward, perClassPoints } = useStudentPocket()
  const queryClient = useQueryClient()
  useStudentTabPrefetch(home.data !== undefined)

  const homeData = home.data
  const name = homeData?.student.nickname || homeData?.student.full_name || ''
  const classes = homeData?.classes ?? []
  const courses = homeData?.courses ?? deriveCourses(classes)

  // Points card state (one rule, mirroring the Rewards page): redeemable
  // now beats distance-to-next; distance names classes within five, else
  // points. Zero balance follows the same rule.
  const redeemable = (catalogue.data?.rewards ?? []).filter((r) => !r.redeemed && r.points <= balance)
  const pointsLine = pointsStatusLine(balance, redeemable, nearestReward, perClassPoints)
  const pointsLabel =
    formatPoints(balance) + ' points.' + (pointsLine ? ' ' + pointsLine + '.' : '') + ' View rewards.'

  const hour = new Date().getHours()
  const greeting = hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening'
  const todayLabel = new Date().toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' })

  return (
    <PocketGate needs={['home']} loading="Loading classes and points…" failed="Home couldn't load">
    <div>
      <header className="student-welcome">
        <p className="mb-1 text-sub font-medium text-secondary">{todayLabel}</p>
        <h1 className="text-2xl font-semibold text-ink">{greeting}{name ? ', ' + name : ''}</h1>
      </header>

      <section className="student-wallet mt-5 block" aria-label="Student Pass">
        <PassLines />
        <WarwickMark className="wallet-mark" />
        <span className="wallet-identity">
          Student Pass
          {homeData?.student.wcode && <span className="whitespace-nowrap font-mono">{homeData.student.wcode}</span>}
        </span>
        <span className="relative block text-sub font-medium">Your points</span>
        <span className="wallet-amount relative block font-semibold leading-none">
          <BalanceNumber value={balance} />
        </span>
        {redeemable.length === 0 && nearestReward && balance > 0 ? (
          <span className="relative mt-4 block">
            <ProgressBar onDark value={balance} max={nearestReward.points} label={nearestReward.name} />
          </span>
        ) : null}
        <Link to="/student/rewards" onPointerDown={() => prefetchStudentCatalogue(queryClient)}
          aria-label={pointsLabel}
          className="wallet-link relative mt-4 flex min-h-touch flex-wrap items-center justify-between gap-2 text-sub font-medium">
          {pointsLine}
          <span className="inline-flex items-center">View rewards <Chevron /></span>
        </Link>
      </section>

      {catalogue.isError && (
        <p role="alert" className="mt-3 text-secondary">
          Couldn’t check reward progress.{' '}
          <button className="min-h-touch text-tealdeep" onClick={() => void catalogue.refetch()}>Try again</button>
        </p>
      )}

      {!homeData || courses.length === 0 ? (
        <div className="mt-10 flex flex-col items-center px-4 py-10 text-center">
          <CalendarSpot className="h-24 w-auto" />
          <p className="mt-4 text-lg font-medium text-ink">No classes yet</p>
          <p className="mt-1.5 text-md text-secondary">Ask your teacher or the office to check your enrolment. If class is open, tap Scan above.</p>
        </div>
      ) : (
        <CourseList key={homeData.student.student_id} studentId={homeData.student.student_id} courses={courses} classes={classes} />
      )}

    </div>
    </PocketGate>
  )
}

const searchThreshold = 4
const monthName = new Intl.DateTimeFormat('en', { month: 'long', timeZone: 'UTC' })

function cycleDate(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : value + ' ' + monthName.format(date)
}

function matchesCourse(course: StudentHomeCourse, terms: string[]) {
  if (!terms.length) return true
  const text = [course.course_name, course.teacher_name, cycleDate(course.starts_on), cycleDate(course.ends_on)]
    .join(' ').normalize('NFKC').toLowerCase()
  return terms.every(term => text.includes(term))
}

function loadPins(key: string): number[] {
  try {
    const ids: unknown = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(ids) ? ids.filter(Number.isSafeInteger) : []
  } catch {
    return []
  }
}

function CourseList({ courses, studentId, classes }: { courses: StudentHomeCourse[]; studentId: string; classes: StudentClass[] }) {
  const storageKey = 'warwick.coursePins.' + studentId
  const [pins, setPins] = useState(() => loadPins(storageKey))
  const [query, setQuery] = useState('')
  const [temporary, setTemporary] = useState(false)
  const searchRef = useRef<HTMLInputElement>(null)
  const reduceMotion = useReducedMotion()
  const searchable = courses.length >= searchThreshold
  const terms = searchable ? query.normalize('NFKC').toLowerCase().split(/[\s()–—-]+/).filter(Boolean) : []
  const pinned = new Set(pins)
  const results = courses.filter(course => matchesCourse(course, terms)).sort((a, b) =>
    Number(pinned.has(b.course_id)) - Number(pinned.has(a.course_id)) || byName(a, b),
  )

  function togglePin(id: number) {
    const next = pinned.has(id) ? pins.filter(pin => pin !== id) : [...pins, id]
    setPins(next)
    try {
      localStorage.setItem(storageKey, JSON.stringify(next))
      setTemporary(false)
    } catch {
      setTemporary(true)
    }
  }

  function clearSearch() {
    setQuery('')
    searchRef.current?.focus()
  }

  return (
    <section aria-labelledby="your-classes-heading" className="mt-8 pb-6">
      <h2 id="your-classes-heading" className="text-xl font-semibold text-ink">Your classes</h2>
      {courses.some(c => c.attendance?.length && c.attendance.length <= 20) && (
        <p className="mt-2 text-sub text-secondary">Filled = attended · ✕ missed · Ring = next or live · Plain = upcoming</p>
      )}
      {searchable && (
        <div className="course-search">
          <svg aria-hidden="true" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round">
            <circle cx="10.5" cy="10.5" r="7.5" /><path d="m16 16 5 5" />
          </svg>
          <input
            ref={searchRef}
            type="search"
            aria-label="Search by course, teacher or cycle"
            placeholder="Course, teacher or cycle"
            value={query}
            autoComplete="off"
            onChange={event => setQuery(event.target.value)}
            onKeyDown={event => {
              if (event.key === 'Escape' && !event.nativeEvent.isComposing) clearSearch()
            }}
          />
          {query && (
            <button type="button" aria-label="Clear search" onClick={clearSearch}>
              <svg aria-hidden="true" width="19" height="19" viewBox="0 0 20 20">
                <circle cx="10" cy="10" r="9" fill="currentColor" />
                <path d="m7 7 6 6m0-6-6 6" stroke="var(--color-surface)" strokeWidth="1.7" strokeLinecap="round" />
              </svg>
            </button>
          )}
        </div>
      )}
      {temporary && <p role="status" className="mt-3 text-sub text-secondary">Pins are temporary because browser storage is unavailable.</p>}
      <div role="status" className={results.length ? 'sr-only' : 'py-8 text-center text-secondary'}>
        {results.length === 0 ? 'No matching classes. Try another course, teacher or cycle.' :
          terms.length ? results.length + (results.length === 1 ? ' class found' : ' classes found') : ''}
      </div>
      <ul className="course-list mt-2">
        {results.map(course => (
          <motion.li key={course.course_id} className="relative"
            layout={reduceMotion ? false : 'position'} layoutDependency={pins}
            transition={{ layout: { type: 'spring', stiffness: 430, damping: 37 } }}
          >
            <CourseRow course={course} />
            <LiveClasses course={course} classes={classes} />
            <button
              type="button"
              className="course-pin"
              aria-label={'Pin ' + course.course_name}
              aria-describedby={'course-summary-' + course.course_id}
              aria-pressed={pinned.has(course.course_id)}
              title={pinned.has(course.course_id) ? 'Unpin course' : 'Pin course'}
              onClick={() => togglePin(course.course_id)}
            >
              <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round" strokeLinecap="round">
                <path d="M7 3h10v2l-1.5 1.5v5l3.5 3V16H5v-1.5l3.5-3v-5L7 5z" />
                <path d="M12 16v6" />
              </svg>
              <span className="text-sub">{pinned.has(course.course_id) ? 'Unpin' : 'Pin'}</span>
            </button>
          </motion.li>
        ))}
      </ul>
    </section>
  )
}

function Chevron() {
  return (
    <svg aria-hidden="true" className="student-chevron shrink-0" width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
      <path d="m7 4 5 5-5 5"/>
    </svg>
  )
}
function LiveClasses({ course, classes }: { course: StudentHomeCourse; classes: StudentClass[] }) {
  const live: (StudentClass | NonNullable<StudentHomeCourse['next']>)[] = classes.filter(row => row.course_id === course.course_id && row.status === 'live')
  if (live.length === 0 && course.next?.status === 'live') {
    live.push(course.next)
  }
  if (!live.length) return null
  return (
    <ul aria-label={course.course_name} className="mb-4 space-y-3">
      {live.map(row => (
        <SessionCard key={row.session_id} sessionId={row.session_id} sessionName={row.session_name}
          startsAt={row.starts_at} status={row.status} points={row.points} checkedIn={row.checked_in} pointsEarned={'points_earned' in row ? row.points_earned : undefined} />
      ))}
    </ul>
  )
}

function CourseRow({ course }: { course: StudentHomeCourse }) {
  const queryClient = useQueryClient()
  const label = classLabel(course)
  const finished = label === 'Finished'
  const summaryId = 'course-summary-' + course.course_id
  return (
    <Link
      to={'/student/courses/' + course.course_id}
      onPointerDown={() => prefetchStudentCourse(queryClient, course.course_id)}
      aria-label={'View details for ' + course.course_name}
      aria-describedby={summaryId}
      className="student-course block py-5"
    >
      <span className="block pr-11">
        <span className={`text-lg font-semibold leading-snug ${finished ? 'text-secondary' : 'text-ink'}`}>
          {course.course_name}
        </span>
      </span>
      <span id={summaryId} className="mt-1 block pr-11 text-base text-secondary">
        {label}
        {course.held > 0 && <span> · Attended {course.attended} of {course.held}.</span>}
        {course.teacher_name ? <span> · {course.teacher_name}</span> : null}
      </span>
      <AttendanceDots course={course} />
    </Link>
  )
}
function AttendanceDots({ course }: { course: StudentHomeCourse }) {
  const states = course.attendance ?? []
  if (states.length === 0) return null
  if (states.length > 20) {
    return (
      <span className="mt-4 block">
        <ProgressBar value={course.attended} max={course.held} label={'Attended in ' + course.course_name} />
      </span>
    )
  }
  const nextIdx = nextClassIndex(states)
  return (
    <span aria-hidden="true" className="attendance-list mt-4 flex flex-wrap items-center">
      {states.map((dot, i) => (
        <span
          key={dot.seq}
          data-attendance-dot={dot.state}
          className={[
            'flex items-center justify-center rounded-full border font-semibold leading-none tabular-nums',
            dot.state === 'attended' ? 'border-ink bg-ink text-surface' : '',
            dot.state === 'missed' ? 'border-line bg-surface text-muted' : '',
            i === nextIdx ? 'border-tealdeep bg-tealsoft text-tealdeep' : '',
            (dot.state === 'upcoming' || dot.state === 'live') && i !== nextIdx ? 'border-transparent bg-subtle text-secondary' : '',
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
function nextClassIndex(states: StudentHomeCourse['attendance']) {
  const live = states.findIndex(s => s.state === 'live')
  return live >= 0 ? live : states.findIndex(s => s.state === 'upcoming')
}

function classLabel(course: StudentHomeCourse): string {
  const states = course.attendance ?? []
  if (states.length > 0) {
    const idx = nextClassIndex(states)
    if (idx === -1) return 'Finished'
    const base = 'Class ' + (idx + 1) + ' of ' + states.length
    return base
  }
  if (!course.next) return course.held ? 'Finished' : 'No upcoming classes'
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
  if (nearest) return rewardDistance(nearest.points - balance, perClass) + ' to ' + nearest.name
  return ''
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


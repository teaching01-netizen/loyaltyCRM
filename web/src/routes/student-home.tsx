import { useRef, useState } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Link } from 'react-router-dom'

import { formatDateTime, formatPoints, plural } from '../shared/format'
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
import { ScanButton, SessionCard, useClassChoice } from '../shared/session-card'
import { PocketGate } from '../shared/student-panels'
import { BalanceNumber, CalendarSpot, PassLines, ProgressBar, WarwickMark } from '../shared/ui/student'

export function StudentHomeRoute() {
  useStudentHomeInterest()
  const { home, catalogue, balance, nearestReward, perClassPoints } = useStudentPocket()
  const queryClient = useQueryClient()
  useStudentTabPrefetch(home.data !== undefined)

  const homeData = home.data
  const classes = homeData?.classes ?? []
  const courses = homeData?.courses ?? deriveCourses(classes)

  // Points card state (one rule, mirroring the Rewards page): redeemable
  // now beats distance-to-next; distance names classes within five, else
  // points. Zero balance follows the same rule.
  const redeemable = (catalogue.data?.rewards ?? []).filter((r) => !r.redeemed && r.points <= balance)
  const pointsLine = pointsStatusLine(balance, redeemable, nearestReward, perClassPoints)
  const pointsLabel =
    formatPoints(balance) + ' points.' + (pointsLine ? ' ' + pointsLine + '.' : '') + ' View rewards.'

  return (
    <PocketGate needs={['home']} loading="Loading classes and points…" failed="Home couldn't load">
    <div>
      <h1 className="sr-only">Classes and check-in</h1>
      <section className="student-wallet block" aria-label="Student Pass">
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
          <p className="mt-1.5 text-md text-secondary">Ask your teacher or the office to check your enrolment.</p>
          <ScanButton />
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
  const [announcement, announce] = useState('')
  const [query, setQuery] = useState('')
  const [temporary, setTemporary] = useState(false)
  const searchRef = useRef<HTMLInputElement>(null)
  const reduceMotion = useReducedMotion()
  const searchable = courses.length >= searchThreshold
  const terms = searchable ? query.normalize('NFKC').toLowerCase().split(/[\s()–—-]+/).filter(Boolean) : []
  const pinned = new Set(pins)
  const now = Date.now()
  const groups = courses.map(course => {
    const rows: (StudentClass | NonNullable<StudentHomeCourse['next']>)[] =
      classes.filter(row => row.course_id === course.course_id)
    if (course.next && !rows.some(row => row.session_id === course.next?.session_id)) rows.push(course.next)
    const live = rows.filter(row => row.status === 'live')
      .sort((a, b) => Number(a.checked_in) - Number(b.checked_in))
    const scheduled = rows.filter(row => row.status === 'scheduled' && !row.checked_in)
    const dated = scheduled.flatMap(row => row.starts_at
      ? [{ name: row.session_name, date: row.starts_at, time: Date.parse(row.starts_at) }] : [])
      .sort((a, b) => a.time - b.time)
    const next = dated.find(row => row.time > now)
    const elapsed = dated.filter(row => row.time <= now).at(-1)
    const undated = scheduled.find(row => !row.starts_at)
    return {
      course, live, elapsed, next, undated,
      start: next?.time ?? Infinity,
      open: live.filter(row => !row.checked_in).length,
    }
  })
  const openCount = groups.reduce((sum, group) => sum + group.open, 0)
  const choice = useClassChoice(openCount)
  const firstStart = Math.min(...groups.map(group => group.start))
  const matches = new Set(groups.filter(({ course }) => matchesCourse(course, terms)))
  const results = groups.filter(group => group.open || matches.has(group)).sort((a, b) =>
    Number(!!b.open) - Number(!!a.open) ||
    Number(pinned.has(b.course.course_id)) - Number(pinned.has(a.course.course_id)) ||
    Number(!!b.live.length) - Number(!!a.live.length) ||
    a.start - b.start ||
    byName(a.course, b.course),
  )

  function togglePin(course: StudentHomeCourse) {
    const id = course.course_id
    announce(course.course_name + (pinned.has(id) ? ' unpinned' : ' pinned'))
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
    <section aria-labelledby="your-classes-heading" className="mt-5 pb-6">
      <h2 id="your-classes-heading" className="text-xl font-semibold text-ink">Your classes</h2>
      <span className="sr-only" role="status">{announcement}</span>
      {choice && <p className="mt-2 text-secondary">Choose your class to check in.</p>}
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
      {results.length > matches.size && <p className="mt-2 text-sub text-secondary">Open check-ins stay visible during search.</p>}
      {temporary && <p role="status" className="mt-3 text-sub text-secondary">Pins are temporary because browser storage is unavailable.</p>}
      <div role="status" className={matches.size ? 'sr-only' : 'py-8 text-center text-secondary'}>
        {matches.size === 0 ? 'No matching classes. Try another course, teacher or cycle.' :
          terms.length ? matches.size + (matches.size === 1 ? ' class found' : ' classes found') : ''}
      </div>
      <ul className="course-list">
        {results.map(({ course, live, next, elapsed, undated }) => (
          <motion.li key={course.course_id} className="relative"
            layout={reduceMotion ? false : 'position'} layoutDependency={pins}
            transition={{ layout: { type: 'spring', stiffness: 380, damping: 39 } }}
          >
            <CourseRow course={course} elapsed={!!elapsed} />
            {live.length > 0 && (
              <ul aria-label={course.course_name} className="mb-4 space-y-3">
                {live.map(row => <SessionCard key={row.session_id} row={row} choice={choice} courseName={course.course_name} />)}
              </ul>
            )}
            {elapsed && !live.length && (
              <p className="mb-3 text-sub text-secondary">{elapsed.name} · {formatDateTime(elapsed.date)}<br />
                Check-in isn’t open. Ask your teacher.
              </p>
            )}
            {(next || undated) && (
              <div className="mb-4 text-sub text-secondary">
                <p className="font-medium text-ink">{next
                  ? (next.time === firstStart ? 'Next' : 'Later') + ' · ' + formatDateTime(next.date)
                  : 'Time to be confirmed'}</p>
                <p>{next?.name ?? undated?.session_name} · Check-in hasn’t opened</p>
              </div>
            )}
            <button
              type="button"
              className="course-pin"
              aria-label={'Pin ' + course.course_name}
              aria-describedby={'course-summary-' + course.course_id}
              aria-pressed={pinned.has(course.course_id)}
              title={pinned.has(course.course_id) ? 'Unpin course' : 'Pin course'}
              onClick={() => togglePin(course)}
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
      {!openCount && <ScanButton />}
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
function CourseRow({ course, elapsed }: { course: StudentHomeCourse; elapsed: boolean }) {
  const queryClient = useQueryClient()
  const label = classLabel(course, elapsed)
  const finished = label === 'Finished'
  const summaryId = 'course-summary-' + course.course_id
  return (
    <Link
      viewTransition
      to={'/student/courses/' + course.course_id}
      onPointerDown={() => prefetchStudentCourse(queryClient, course.course_id)}
      aria-label={'View details for ' + course.course_name}
      aria-describedby={summaryId}
      className="student-course block py-3"
    >
      <span className="block pr-14">
        <span style={{ viewTransitionName: `course-${course.course_id}` }} className={`inline-block text-lg font-semibold leading-snug ${finished ? 'text-secondary' : 'text-ink'}`}>
          {course.course_name}
        </span>
        <span className="ml-2 inline-flex items-center text-sub font-medium text-tealdeep">Class details <Chevron /></span>
      </span>
      <span id={summaryId} className="mt-1 block pr-14 text-base text-secondary">
        {label}
        {course.held > 1 && <span> · Attended {course.attended} of {course.held}</span>}
        {course.teacher_name ? <span> · {course.teacher_name}</span> : null}
      </span>
      {course.attendance?.length > 20 && (
        <span className="mt-4 block">
          <ProgressBar value={course.attended} max={course.held} label={'Attended in ' + course.course_name} />
        </span>
      )}
    </Link>
  )
}
function nextClassIndex(states: StudentHomeCourse['attendance']) {
  const live = states.findIndex(s => s.state === 'live')
  return live >= 0 ? live : states.findIndex(s => s.state === 'upcoming')
}

function classLabel(course: StudentHomeCourse, elapsed: boolean): string {
  const states = course.attendance ?? []
  if (states.length > 0) {
    const idx = nextClassIndex(states)
    if (idx === -1) return elapsed ? 'Scheduled' : 'Finished'
    return 'Class ' + (idx + 1) + ' of ' + states.length
  }
  if (!course.next) return elapsed ? 'Scheduled' : course.held ? 'Finished' : 'No upcoming classes'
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


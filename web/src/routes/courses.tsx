import { useState } from 'react'
import { Link } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { SearchField } from '../shared/ui/form'
import { ChevronRight } from '../shared/ui/icons'
import { textLinkClass } from '../shared/ui/link'

import { listCourses } from '../shared/api/ops/courses'
import { qk } from '../shared/api/keys'
import type { CourseRow } from '../shared/api/types'
import { formatDate, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'

// Courses is home. It is not a dashboard: a dashboard of attendance percentages
// would be a metric nobody acts on at 8:55am.
export function CoursesRoute() {
  const [query, setQuery] = useState('')

  const courses = useQuery({
    queryKey: qk.courses(query),
    queryFn: () => listCourses({ q: query }),
    placeholderData: keepPreviousData,
  })

  return (
    <section>
      <h1 className="text-xl">Courses</h1>
      <p className="mt-1 text-sub text-secondary">
        {courses.data
          ? courses.data.truncated
            ? `Showing ${courses.data.courses.length} of ${courses.data.total} courses`
            : `${courses.data.courses.length} ${plural(courses.data.courses.length, 'course')} in attendance`
          : 'Loading courses'}
      </p>

      <div className="mt-6 max-w-search">
        <SearchField label="Search courses" value={query} onQueryChange={setQuery} placeholder="Search courses" />
      </div>

      <div className="mt-6 border-t border-line">
        {queryGate(courses, 'courses', { pending: <SkeletonRows /> })}

        {courses.data && courses.data.courses.length === 0 ? (
          <div className="py-10">
            {query ? (
              <>
                <p className="text-base text-ink">No course matches “{query}”.</p>
                <button
                  type="button"
                  onClick={() => setQuery('')}
                  className={`mt-2 -mx-2 px-2 ${textLinkClass}`}
                >
                  Clear the search
                </button>
              </>
            ) : (
              <>
                <p className="text-base text-ink">No courses in attendance.</p>
                <p className="mt-1 text-sub text-secondary">
                  Courses appear here once a coordinator adds an attendance campaign.
                </p>
              </>
            )}
          </div>
        ) : null}

        <ul>
          {courses.data?.courses.map((course) => {
            // The whole row is the tap target, and it opens the course's
            // class list first (every Class Attendance session) — never
            // a room directly, so tapping a course cannot land a teacher
            // in seq 4 when they meant seq 1. The room is one more tap
            // from that list, with a shortcut card for the live/next
            // class. One link, one tab stop.
            // Secondary columns hide below md so the row stays one row
            // and the course name keeps its width on a phone.
            const content = (
              <>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-md font-medium text-ink">{course.name}</p>
                  <p className="mt-0.5 text-sub text-secondary">
                    {formatDate(course.cycle_start)} to {formatDate(course.cycle_end)}
                    {course.teacher ? ` · ${course.teacher}` : ''}
                  </p>
                </div>

                {course.live_session_id ? <Live /> : null}

                <p className="hidden shrink-0 text-sub text-secondary md:block">
                  <span className="num text-ink">{course.enrolled}</span> enrolled
                </p>

                <p className="hidden w-[5.5rem] shrink-0 text-right text-sub text-secondary md:block">
                  {cycleLabel(course.cycle_state)}
                </p>

                <span
                  aria-hidden="true"
                  className="shrink-0 rounded-pill border border-tealdeep/40 bg-tealsoft px-3 py-1.5 text-sub font-medium text-tealdeep"
                >
                  View classes
                </span>
                <ChevronRight className="hidden h-4 w-4 shrink-0 text-muted sm:block" />
              </>
            )
            return (
              <li key={course.course_id} className="border-b border-line">
                <Link
                  to={`/courses/${course.course_id}`}
                  className="flex items-center gap-4 py-3 transition-[color,background-color,border-color,opacity,transform] hover:bg-subtle active:bg-subtle"
                >
                  {content}
                </Link>
              </li>
            )
          })}
        </ul>
      </div>
    </section>
  )
}

function SkeletonRows() {
  return (
    <ul aria-hidden="true">
      {[0, 1, 2, 3, 4, 5].map((i) => (
        <li key={i} className="flex items-center gap-4 border-b border-line py-3">
          <div className="flex-1">
            <div className="h-4 w-1/2 rounded-sm bg-subtle" />
            <div className="mt-2 h-3 w-1/3 rounded-sm bg-subtle" />
          </div>
          <div className="h-4 w-8 rounded-sm bg-subtle" />
          <div className="h-7 w-24 rounded-md bg-subtle" />
        </li>
      ))}
    </ul>
  )
}

// Live is the one dot in the product, and it is here because the state really is
// live: a class is running right now, not because a row looks plain.
function Live() {
  return (
    <span className="flex shrink-0 items-center gap-1.5 text-sub font-medium text-tealdeep">
      <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-teal" />
      Live
    </span>
  )
}

function cycleLabel(state: CourseRow['cycle_state']): string {
  switch (state) {
    case 'in_cycle':
      return 'In cycle'
    case 'upcoming':
      return 'Starts soon'
    case 'ended':
      return 'Ended'
  }
}


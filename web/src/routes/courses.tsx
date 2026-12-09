import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { CourseList, CourseRow } from '../shared/api/types'
import { formatDate, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'

// Courses is home. It is not a dashboard: a dashboard of attendance percentages
// would be a metric nobody acts on at 8:55am.
export function CoursesRoute() {
  const [query, setQuery] = useState('')
  const navigate = useNavigate()

  const courses = useQuery({
    queryKey: qk.courses(query),
    queryFn: () => api<CourseList>(`/courses?q=${encodeURIComponent(query)}`),
  })

  return (
    <section>
      <h1 className="text-xl">Courses</h1>
      <p className="mt-1 text-sub text-muted">
        {courses.data
          ? courses.data.truncated
            ? `Showing ${courses.data.courses.length} of ${courses.data.total} courses`
            : `${courses.data.courses.length} ${plural(courses.data.courses.length, 'course')} in attendance`
          : 'Loading courses'}
      </p>

      <label className="mt-6 block">
        <span className="sr-only">Search courses</span>
        <input
          type="search"
          placeholder="Search courses"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-10 w-full max-w-[24rem] rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        />
      </label>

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
                  className="mt-2 text-sub text-tealdeep"
                >
                  Clear the search
                </button>
              </>
            ) : (
              <>
                <p className="text-base text-ink">No courses in attendance.</p>
                <p className="mt-1 text-sub text-muted">
                  Courses appear here once a coordinator adds an attendance campaign.
                </p>
              </>
            )}
          </div>
        ) : null}

        <ul>
          {courses.data?.courses.map((course) => {
            const target = course.live_session_id ?? course.next_session_id
            return (
              <li key={course.course_id} className="border-b border-line">
                <div className="flex items-center gap-4 py-3">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-md font-medium text-ink">{course.name}</p>
                    <p className="mt-0.5 text-sub text-muted">
                      {formatDate(course.cycle_start)} to {formatDate(course.cycle_end)}
                      {course.teacher ? ` · ${course.teacher}` : ''}
                    </p>
                  </div>

                  {course.live_session_id ? <Live /> : null}

                  <p className="shrink-0 text-sub text-muted">
                    <span className="num text-ink">{course.enrolled}</span> enrolled
                  </p>

                  <p className="w-[5.5rem] shrink-0 text-right text-sub text-muted">
                    {cycleLabel(course.cycle_state)}
                  </p>

                  {target ? (
                    <button
                      type="button"
                      onClick={() => navigate(`/rooms/${target}`)}
                      className="shrink-0 rounded-md border border-line px-3 py-1.5 text-sub font-medium text-ink transition-transform duration-140 ease-spring"
                    >
                      Open room
                    </button>
                  ) : (
                    <span className="w-[6.5rem] shrink-0 text-right text-sub text-muted">
                      No class yet
                    </span>
                  )}
                </div>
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


import { Pagination, usePage, pageSize } from '../shared/ui/pagination'
import { useFilter, useListContext } from '../shared/use-filter'
import { Link } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { warmClasses } from '../app/attendance-intent'
import { SearchField } from '../shared/ui/form'
import { ChevronRight } from '../shared/ui/icons'
import { textLinkClass } from '../shared/ui/link'

import { listCourses } from '../shared/api/ops/courses'
import { qk } from '../shared/api/keys'
import { formatDate, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'

// Courses is home. It is not a dashboard: a dashboard of attendance percentages
// would be a metric nobody acts on at 8:55am.
export function CoursesRoute() {
  const { linkState } = useListContext()
  const [query, setQuery] = useFilter('query')

  const [live, setLive] = useFilter('live')
  const liveOnly = live === '1'
  const paging = usePage()
  const courses = useQuery({
    queryKey: [...qk.courses(query), liveOnly, paging.page],
    queryFn: () => listCourses({ q: query, live: liveOnly, page: paging.page, limit: pageSize }),
    placeholderData: keepPreviousData,
  })

  const visible = courses.data?.courses ?? []
  const total = courses.data?.total ?? visible.length

  return (
    <section>
      <div className="flex flex-col items-start gap-4">
        <div>
          <h1>Class Attendance</h1>
          <p className="mt-1.5 text-sub text-secondary" role="status">
            {courses.isError ? 'Unable to load courses' : courses.isPlaceholderData ? 'Updating courses…' : courses.data
              ? `${total} ${plural(total, 'course')} ${liveOnly ? 'live now' : 'in attendance'}`
              : 'Loading courses'}
          </p>
        </div>
        <div className="w-full sm:w-72">
          <SearchField label="Search courses" value={query} onQueryChange={setQuery} placeholder="Search courses" />
        </div>
      </div>

      <div role="group" aria-label="Attendance filter" className="mt-6 flex gap-6 border-b border-line">
        {['All courses', 'Live now'].map((label, index) => (
          <button key={label} type="button" aria-pressed={liveOnly === (index === 1)}
            onClick={() => setLive(index === 1 ? '1' : '')}
            className="h-11 border-b-2 border-transparent text-base font-medium text-secondary hover:text-ink aria-pressed:border-tealdeep aria-pressed:text-tealdeep">
            {label}
          </button>
        ))}
      </div>
      <div className="staff-list @container mt-4" aria-busy={courses.isFetching} inert={courses.isPlaceholderData || undefined}>
        {visible.length > 0 && (
          <div aria-hidden="true" className="hidden @[53rem]:block">
            <div className="course-row border-b border-line py-3 text-sub font-medium text-secondary">
              <span>Course</span><span>Teacher</span><span className="text-right">Enrolled</span>
            </div>
          </div>
        )}
        {courses.data && liveOnly && !visible.length && (
          <p className="py-10 text-base">No live classes in these results.</p>
        )}
        {queryGate(courses, 'courses', { pending: <SkeletonRows /> })}

        {courses.data && !liveOnly && courses.data.courses.length === 0 ? (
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
          {visible.map((course) => {
            const content = (
              <>
                <div className="min-w-0">
                  <div className="flex items-center gap-3">
                    <p className="min-w-0 break-words text-md font-semibold text-ink">{course.name}</p>
                    {course.live_session_id ? <Live /> : null}
                  </div>
                  <p className="mt-1 text-sub text-secondary">
                    {formatDate(course.cycle_start)} – {formatDate(course.cycle_end)}
                  </p>
                  <p className="mt-1 text-sub text-secondary @[53rem]:hidden">
                    {course.teacher && `${course.teacher} · `}{course.enrolled} enrolled
                  </p>
                </div>
                <span className="hidden truncate text-base @[53rem]:block" title={course.teacher}>{course.teacher || '—'}</span>
                <span className="hidden text-right tabular-nums @[53rem]:block">{course.enrolled}<span className="sr-only"> enrolled</span></span>
                <span className="sr-only">View classes</span>
                <ChevronRight className="h-4 w-4 text-muted group-hover:text-tealdeep" />
              </>
            )
            return (
              <li key={course.course_id} className="course-line border-b border-line">
                <Link state={linkState}
                  to={`/courses/${course.course_id}`}
                  onPointerEnter={warmClasses}
                  onFocus={warmClasses}
                  className="course-row group -mx-3 rounded-md px-3 py-4 transition-colors hover:bg-subtle focus-visible:outline-tealdeep active:bg-subtle"
                >
                  {content}
                </Link>
              </li>
            )
          })}
        </ul>
        {courses.data && <Pagination {...paging} total={courses.data.total ?? courses.data.courses.length} disabled={courses.isPlaceholderData} />}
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


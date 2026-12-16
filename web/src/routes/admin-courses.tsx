import { LocalList, Pagination, usePage, pageSize } from '../shared/ui/pagination'
import { snackbar } from '../shared/snackbar'
import { meQuery } from '../shared/api/ops/session'
import { useFilter, useListContext } from '../shared/use-filter'
import { queryGate } from '../shared/ui/async'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { createCourse, getCourseCampaigns, enrollStudents, listCourses, listEnrollments, listTeachers, removeEnrollment, setCourseActive, updateCourse } from '../shared/api/ops/courses'
import { listCampaigns } from '../shared/api/ops/campaigns'
import { searchStudents } from '../shared/api/ops/students'
import { qk } from '../shared/api/keys'
import type { CourseCampaignLinks, CourseRow, Student } from '../shared/api/types'
import { formatDate } from '../shared/format'
import { SearchField, Checkbox, ConfirmDialog, Field, FormActions, FormError, Select, TextArea, TextInput, useEntityForm } from '../shared/ui/form'
import { Button, buttonClass } from '../shared/ui/button'
import { BottomDialog } from '../shared/ui/dialog'
import { ChevronRight } from '../shared/ui/icons'
import { BackLink, TextLink } from '../shared/ui/link'
import { ImageUploadField, ImportButton, TemplateLink } from '../shared/ui/file-controls'

// The course form. It is the one screen that generates work: picking an
// attendance campaign and a class count creates the class rows.
export function AdminCoursesRoute() {
  const { linkState } = useListContext()
  const canOpenRoom = useQuery(meQuery).data?.permissions.includes('class_attendance') ?? false
  const [editing, setEditing] = useState<CourseRow | null>(null)
  const [creating, setCreating] = useState(false)
  const [archiving, setArchiving] = useState<CourseRow | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [formPending, setFormPending] = useState(false)
  const paging = usePage()
  const [courseQuery, setCourseQuery] = useFilter('query')
  const [statusFilter, setStatusFilter] = useFilter('status', '', ['', 'active', 'inactive'] as const)
  const [from, setFrom] = useFilter('from')
  const [to, setTo] = useFilter('to')
  const formRef = useRef<HTMLFormElement>(null)
  const queryClient = useQueryClient()

  const formOpen = creating || editing !== null
  const closeForm = () => {
    setCreating(false)
    setEditing(null)
    setFormPending(false)
  }

  const courses = useQuery({
    queryKey: [...qk.courses(`admin:${statusFilter}:${from}:${to}`), courseQuery, paging.page],
    queryFn: () =>
      listCourses({
        includeArchived: true, q: courseQuery, page: paging.page, limit: pageSize,
        status: statusFilter || undefined,
        from: from || undefined,
        to: to || undefined,
      }),
    placeholderData: keepPreviousData,
  })

  const toggle = useMutation({
    mutationFn: ({ id, active }: { id: number; active: boolean }) =>
      setCourseActive(id, active),
    onSuccess: () => {
      setNotice(null)
      snackbar.show('Course status updated.')
      setArchiving(null)
      void queryClient.invalidateQueries({ queryKey: qk.coursesPrefix() })
    },
    onError: (err) => {
      // While the archive dialog is open it carries the error itself.
      if (!archiving) setNotice(problemDetail(err, 'The course could not be updated. Try again.'))
    },
  })

  return (
    <section>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl">Courses</h1>
          {queryGate(courses, 'courses')}
          <p className="mt-1 text-sub text-secondary">
            {courses.data
              ? `${courses.data.courses.length} ${courses.data.courses.length === 1 ? 'course' : 'courses'}`
              : 'Loading courses'}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <TemplateLink kind="courses" />
          <ImportButton
            path="/imports/courses"
            onDone={() => void queryClient.invalidateQueries({ queryKey: qk.coursesPrefix() })}
          />
          <Button
            variant="primary" size="sm"
            onClick={() => {
              setCreating(true)
              setEditing(null)
              setFormPending(false)
            }}
          >
            New course
          </Button>
        </div>
      </div>

      {formOpen ? (
        <BottomDialog
          open
          dismissible={!formPending}
          onOpenChange={(next) => {
            if (!next && !formPending) {
              closeForm()
            }
          }}
          title={editing ? 'Edit course' : 'New course'}
          onOpenAutoFocus={(event) => {
            event.preventDefault()
            formRef.current?.querySelector<HTMLInputElement>('[data-first-field]')?.focus()
          }}
        >
          <CourseForm
            key={editing?.course_id ?? 'new'}
            course={editing}
            formRef={formRef}
            onPendingChange={setFormPending}
            onDone={closeForm}
          />
        </BottomDialog>
      ) : null}

      {notice ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {notice}
        </p>
      ) : null}

      <div className="mt-6 max-w-search">
        <SearchField label="Search courses" placeholder="Course name" value={courseQuery} onQueryChange={setCourseQuery} />
      </div>
      <div className="mt-6 grid gap-4 sm:grid-cols-3">
        <Field label="Status">
          {(id, invalid) => (
            <Select
              id={id}
              invalid={invalid}
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value as '' | 'active' | 'inactive')}
            >
              <option value="">All</option>
              <option value="active">Active</option>
              <option value="inactive">Inactive</option>
            </Select>
          )}
        </Field>
        <Field label="Starts from">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          )}
        </Field>
        <Field label="Starts to">
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          )}
        </Field>
      </div>

      {courses.isPlaceholderData && <p role="status">Updating courses…</p>}
      <div inert={courses.isPlaceholderData || undefined} aria-busy={courses.isPlaceholderData} className="mt-6 border-t border-line">
        {courses.data?.courses.map((course) => (
          <div
            key={course.course_id}
            className="group relative flex flex-wrap items-center gap-4 border-b border-line py-3 transition-[color,background-color,border-color,opacity,transform] hover:bg-subtle active:bg-subtle"
          >
            <div className="min-w-0 basis-56 flex-1">
              {/* Stretched link: the name covers the whole row (after:inset-0
                  against the relative row) so any tap lands on Enrol, while
                  the row actions below stay clickable above it. */}
              <Link state={linkState}
                to={`/admin/courses/${course.course_id}/enrol`}
                className="block truncate text-base font-medium text-ink after:absolute after:inset-0 after:content-[''] group-hover:underline focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-tealdeep"
              >
                {course.name}
                <ChevronRight className="ml-1 inline h-4 w-4 align-[-2px] text-muted" />
              </Link>
              <p className="mt-0.5 text-sub text-secondary">
                {formatDate(course.cycle_start)} to {formatDate(course.cycle_end)} ·{' '}
                {course.teacher || 'No teacher'} ·{' '}
                <span className="num">{course.enrolled}</span> enrolled · {cycleLabel(course.cycle_state)}
              </p>
            </div>

            <span
              className={[
                'relative z-10 inline-flex shrink-0 items-center gap-1.5 rounded-pill border px-3 py-1 text-sub font-medium',
                course.is_active
                  ? 'border-tealdeep/40 bg-tealsoft text-tealdeep'
                  : 'border-line bg-subtle text-secondary',
              ].join(' ')}
            >
              <span
                aria-hidden="true"
                className={`h-1.5 w-1.5 rounded-full ${course.is_active ? 'bg-teal' : 'bg-muted'}`}
              />
              {course.is_active ? 'Active' : 'Inactive'}
            </span>

            {canOpenRoom && course.is_active && (course.live_session_id || course.next_session_id) ? (
              <Link state={linkState}
                to={`/rooms/${course.live_session_id ?? course.next_session_id}`}
                className="relative z-10 inline-flex min-h-11 md:min-h-8 shrink-0 items-center rounded-pill border border-tealdeep/40 bg-tealsoft px-3 text-sub font-medium text-tealdeep"
              >
                Open room
              </Link>
            ) : null}

            <Link state={linkState}
              to={`/admin/courses/${course.course_id}/enrol`}
              className={buttonClass({ variant: 'secondary', size: 'xs', className: 'relative z-10 shrink-0' })}
            >
              Enrol
            </Link>

            <Button
              variant="secondary"
              size="xs"
              className="relative z-10 shrink-0"
              onClick={() => {
                setEditing(course)
                setCreating(false)
                setFormPending(false)
              }}
            >
              Edit
            </Button>

            <Button
              variant={course.is_active ? 'dangerQuiet' : 'secondary'}
              size="xs"
              className="relative z-10 shrink-0"
              pending={!course.is_active && toggle.isPending && toggle.variables?.id === course.course_id}
              pendingLabel="Working…"
              onClick={() =>
                course.is_active
                  ? setArchiving(course)
                  : toggle.mutate({ id: course.course_id, active: true })
              }
            >
              {course.is_active ? 'Archive' : 'Restore'}
            </Button>
          </div>
        ))}

        {courses.data && <Pagination {...paging} total={courses.data.total ?? courses.data.courses.length} disabled={courses.isPlaceholderData} />}
        {courses.data && courses.data.courses.length === 0 ? (
          <p className="py-10 text-base text-ink">
            {courseQuery || statusFilter || from || to
              ? 'No courses match these filters.'
              : 'No courses yet. Create the first one.'}
          </p>
        ) : null}
      </div>

      {archiving ? (
        <ConfirmDialog
          open
          title={`Archive ${archiving.name}?`}
          description="Students can no longer see this course. Enrolments and history are kept, and it can be restored."
          confirmLabel="Archive course"
          busy={toggle.isPending}
          error={toggle.isError ? problemDetail(toggle.error, 'The course could not be updated. Try again.') : null}
          onConfirm={() => toggle.mutate({ id: archiving.course_id, active: false })}
          onClose={() => setArchiving(null)}
        />
      ) : null}
    </section>
  )
}

// computeLinkRevision mirrors the server's link revision format (S03):
// "a:<id|->|e:<id|->|o:<sorted ids, comma-joined>".
function computeLinkRevision(attendance: string, enrollment: string, other: number[]): string {
  const single = (v: string) => (v ? v : '-')
  const sorted = [...other].sort((x, y) => x - y).join(',')
  return `a:${single(attendance)}|e:${single(enrollment)}|o:${sorted}`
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

function CourseForm({
  course,
  formRef,
  onPendingChange,
  onDone,
}: {
  course: CourseRow | null
  formRef: RefObject<HTMLFormElement | null>
  onPendingChange: (pending: boolean) => void
  onDone: () => void
}) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const canLink = useQuery(meQuery).data?.permissions.includes('campaign') ?? false
  const campaigns = useQuery({
    enabled: canLink,
    queryKey: qk.campaigns(''),
    queryFn: () => listCampaigns(),
  })

  const teachers = useQuery({
    queryKey: qk.teachers(),
    queryFn: () => listTeachers(),
  })

  // The campaigns this course already links to, so Edit opens showing the
  // truth instead of None. Applied once: a refetch must not overwrite a
  // choice the coordinator has already made in the form.
  const links = useQuery({
    queryKey: qk.courseCampaigns(course?.course_id ?? 0),
    queryFn: () => getCourseCampaigns(course!.course_id),
    enabled: course !== null,
  })

  const [name, setName] = useState(course?.name ?? '')
  const [detail, setDetail] = useState(course?.detail ?? '')
  const [imageUrl, setImageUrl] = useState(course?.image_url ?? '')
  const [start, setStart] = useState(course?.cycle_start ?? '')
  const [end, setEnd] = useState(course?.cycle_end ?? '')
  const [limit, setLimit] = useState(
    course?.limit_participation_points ? String(course.limit_participation_points) : '',
  )
  const [attendance, setAttendance] = useState('')
  const [enrollment, setEnrollment] = useState('')
  const [otherIDs, setOtherIDs] = useState<number[]>([])
  const [teacher, setTeacher] = useState(course?.teacher_id ?? '')
  const [classCount, setClassCount] = useState(course ? '0' : '10')
  const [active, setActive] = useState(course?.is_active ?? true)

  // S02/S03: each link group the coordinator has deliberately changed is
  // dirty; untouched groups are omitted from the save body entirely, and a
  // refreshed link set re-preselects only untouched groups (never the
  // coordinator's own edits).
  const dirty = useRef({ attendance: false, enrollment: false, other: false })
  const [loadedRevision, setLoadedRevision] = useState('')
  useEffect(() => {
    if (!course || !links.data) {
      return
    }
    // S03: while any group is dirty, a refetch must not advance the
    // loaded revision the save will send -- that would silently bless
    // links the coordinator never loaded. Untouched groups below still
    // take the refreshed values; only the revision stays put until the
    // form is clean.
    const anyDirty = dirty.current.attendance || dirty.current.enrollment || dirty.current.other
    if (!anyDirty) {
      setLoadedRevision(links.data.link_revision ?? '')
    }
    if (!dirty.current.attendance) {
      setAttendance(links.data.attendance_campaign_id ? String(links.data.attendance_campaign_id) : '')
    }
    if (!dirty.current.enrollment) {
      setEnrollment(links.data.enrollment_campaign_id ? String(links.data.enrollment_campaign_id) : '')
    }
    if (!dirty.current.other) {
      setOtherIDs(links.data.other_campaign_ids ?? [])
    }
  }, [course, links.data])
  // A failed (or still loading) link lookup must never become a save:
  // untouched defaults would otherwise send clear flags for both single
  // links and an empty other list (S02).
  const linksBlocked = !!course && (links.isPending || links.isError || !links.data)

  const attendanceCampaigns = campaigns.data?.campaigns.filter((c) => c.kind === 'attendance') ?? []
  const enrollmentCampaigns = campaigns.data?.campaigns.filter((c) => c.kind === 'enrollment') ?? []

  const { error, fields: fieldErrors, submit, pending, confirmation } = useEntityForm({
    deactivate: course?.is_active && !active && {
      label: 'Deactivate course',
      consequence: `${course.name} will be hidden from students and can no longer open classes.`,
    },
    submit: async () => {
      if (course && linksBlocked) {
        // Keyboard submit reaches here even with the button disabled.
        throw new Error('links not loaded')
      }
      const base = {
        name,
        detail,
        image_url: imageUrl,
        teacher_id: teacher ? teacher : null,
        cycle_start: start,
        cycle_end: end,
        is_active: active,
        limit_participation_points: limit ? Number(limit) : null,
        class_count: Number(classCount),
      }
      if (!course) {
        return createCourse({
          ...base,
          enrollment_campaign_id: enrollment ? Number(enrollment) : null,
          attendance_campaign_id: attendance ? Number(attendance) : null,
          clear_enrollment_campaign: false,
          clear_attendance_campaign: false,
          other_campaign_ids: otherIDs,
        })
      }
      // Edit: send only deliberately changed link groups. On edit, None in
      // a picker the coordinator touched means "remove this link"; an
      // untouched group is omitted so the server keeps it (S02).
      const body: Record<string, unknown> = { ...base }
      if (dirty.current.enrollment) {
        body.enrollment_campaign_id = enrollment ? Number(enrollment) : null
        body.clear_enrollment_campaign = enrollment === ''
      }
      if (dirty.current.attendance) {
        body.attendance_campaign_id = attendance ? Number(attendance) : null
        body.clear_attendance_campaign = attendance === ''
      }
      if (dirty.current.other) {
        body.other_campaign_ids = otherIDs
      }
      if (loadedRevision) {
        body.expected_link_revision = loadedRevision
      }
      return updateCourse(course.course_id, body)
    },
    fallback: 'The course could not be saved. Try again.',
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: qk.coursesPrefix() })
      if (course) {
        // S03: seed the exact course-campaigns cache with what was just
        // saved (and refetch it), so an immediate reopen preselects the
        // saved links instead of a stale cache entry.
        const seeded: CourseCampaignLinks = {
          attendance_campaign_id: attendance ? Number(attendance) : undefined,
          enrollment_campaign_id: enrollment ? Number(enrollment) : undefined,
          other_campaign_ids: otherIDs,
          link_revision: computeLinkRevision(attendance, enrollment, otherIDs),
        }
        queryClient.setQueryData(qk.courseCampaigns(course.course_id), seeded)
        void queryClient.invalidateQueries({ queryKey: qk.courseCampaigns(course.course_id) })
      }
      snackbar.show(course ? 'Course saved.' : 'Course created.')
      onDone()
      if (result) {
        navigate(`/admin/courses/${result.course_id}/enrol`)
      }
    },
  })

  // The dialog shell lives in the route, so pending is reported up to
  // gate its dismissal while a save is in flight.
  useEffect(() => {
    onPendingChange(pending)
  }, [pending, onPendingChange])

  return (
    <form ref={formRef} onSubmit={submit}
      data-staff-dirty={imageUrl !== (course?.image_url ?? '') || dirty.current.other || dirty.current.attendance || dirty.current.enrollment}>
      {confirmation}

      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <Checkbox label="Active" checked={active} onChange={setActive} />

        <div className="md:col-span-2">
          <Field label="Name" error={fieldErrors.name}>
            {(id, invalid) => (
              <TextInput data-first-field id={id} invalid={invalid} value={name} onChange={(e) => setName(e.target.value)} />
            )}
          </Field>
        </div>

        <div className="md:col-span-2">
          <Field label="Detail" helper="Optional. One or two sentences for the student catalogue.">
            {(id) => <TextArea id={id} value={detail} onChange={(e) => setDetail(e.target.value)} />}
          </Field>
        </div>

        <div className="grid grid-cols-2 gap-5 md:col-span-2">
          <Field label="Starts" error={fieldErrors.cycle_start}>
            {(id, invalid) => (
              <TextInput id={id} invalid={invalid} type="date" value={start} onChange={(e) => setStart(e.target.value)} />
            )}
          </Field>

          <Field label="Ends" error={fieldErrors.cycle_end}>
            {(id, invalid) => (
              <TextInput id={id} invalid={invalid} type="date" value={end} onChange={(e) => setEnd(e.target.value)} />
            )}
          </Field>
        </div>

        <div className="md:col-span-2">
          <ImageUploadField
            label="Course image"
            value={imageUrl}
            onChange={setImageUrl}
            helper="Upload a PNG or JPEG, or paste a link."
          />
        </div>

        <Field
          label="Teacher"
          helper="Optional. Shown with the course."
          error={fieldErrors.teacher_id}
        >
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={teacher} onChange={(e) => setTeacher(e.target.value)}>
              <option value="">None</option>
              {course?.teacher_id &&
              !(teachers.data?.teachers ?? []).some((t) => t.user_id === course.teacher_id) ? (
                <option value={course.teacher_id}>{course.teacher ?? 'Current teacher'}</option>
              ) : null}
              {(teachers.data?.teachers ?? []).map((t) => (
                <option key={t.user_id} value={t.user_id}>
                  {t.full_name}
                </option>
              ))}
            </Select>
          )}
        </Field>

        {queryGate(teachers, 'teachers')}
        {!canLink ? <p>Campaign access is required to change campaign links.</p> : queryGate(campaigns,'campaigns') ?? <>
        <Field label="Enrolment campaign" error={fieldErrors.enrollment_campaign_id}>
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={enrollment} onChange={(e) => { dirty.current.enrollment = true; setEnrollment(e.target.value) }}>
              <option value="">None</option>
              {enrollmentCampaigns.map((c) => (
                <option key={c.campaign_id} value={c.campaign_id}>
                  {c.name} · {c.points} points
                </option>
              ))}
            </Select>
          )}
        </Field>

        <Field label="Attendance campaign" error={fieldErrors.attendance_campaign_id}>
          {(id, invalid) => (
            <Select
              id={id}
              invalid={invalid}
              value={attendance}
              onChange={(e) => { dirty.current.attendance = true; setAttendance(e.target.value) }}
            >
              <option value="">None</option>
              {attendanceCampaigns.map((c) => (
                <option key={c.campaign_id} value={c.campaign_id}>
                  {c.name} · {c.points} points
                </option>
              ))}
            </Select>
          )}
        </Field>

        <div className="md:col-span-2">
          <Field
            label="Other campaigns"
            helper="Specify-course campaigns attached to this course award only its enrolled students."
          >
            {() => (
              <ul className="max-h-44 list-none space-y-1 overflow-y-auto rounded-md border border-line bg-surface p-3">
                {(campaigns.data?.campaigns ?? [])
                  .filter((c) => c.kind === 'normal' || c.kind === 'specify_course')
                  .map((c) => (
                    <li key={c.campaign_id}>
                      <label className="flex h-9 items-center gap-2.5 text-base text-ink">
                        <input
                          type="checkbox"
                          checked={otherIDs.includes(c.campaign_id)}
                          onChange={(e) => {
                            dirty.current.other = true
                            setOtherIDs((current) =>
                              e.target.checked
                                ? [...current, c.campaign_id]
                                : current.filter((id) => id !== c.campaign_id),
                            )
                          }}
                          className="h-4 w-4 rounded-sm border border-line accent-tealdeep"
                        />
                        {c.name} · {c.points} points
                        {c.kind === 'specify_course' ? ' · specific course' : ''}
                      </label>
                    </li>
                  ))}
              </ul>
            )}
          </Field>
        </div>

        </>}
        {!course ? (
          <Field
            label="Classes"
            helper="One class row per meeting, named Class Attendance 1 to n."
            error={fieldErrors.class_count}
          >
            {(id, invalid) => (
              <TextInput
                id={id}
                invalid={invalid}
                type="number"
                min={0}
                max={100}
                value={classCount}
                onChange={(e) => setClassCount(e.target.value)}
              />
            )}
          </Field>
        ) : null}

        <Field
          label="Participation limit"
          helper="Per class, per student. Blank means unlimited."
          error={fieldErrors.limit_participation_points}
        >
          {(id, invalid) => (
            <TextInput
              id={id}
              invalid={invalid}
              type="number"
              min={1}
              value={limit}
              onChange={(e) => setLimit(e.target.value)}
            />
          )}
        </Field>
      </div>

      <div className="mt-6 space-y-4">
        {course && links.isError ? (
          <p role="alert" className="text-sub text-red">
            The current campaign links could not be loaded, so saving is paused. <button type="button" className="underline" onClick={() => void links.refetch()}>Retry without closing</button>
          </p>
        ) : null}
        <FormError message={error} />
        <FormActions
          submitLabel={course ? 'Save course' : 'Create course'}
          busy={pending}
          disabled={linksBlocked}
        />
      </div>
    </form>
  )
}

// EnrolRoute is the roster screen: search, add, remove.
export function EnrolRoute() {
  const { source, linkState } = useListContext()
  const canViewLedger = useQuery(meQuery).data?.permissions.includes('point') ?? false
  const rawCourseId = Number(useParams().courseId)
  const courseId = Number.isSafeInteger(rawCourseId) && rawCourseId > 0 ? rawCourseId : 0
  const queryClient = useQueryClient()
  const [query, setQuery] = useFilter('query')
  const [removing, setRemoving] = useState<Student | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const enrolled = useQuery({
    queryKey: qk.enrolled(courseId),
    queryFn: () => listEnrollments(courseId),
    enabled: courseId > 0,
  })

  const [studentPage, setStudentPage] = useState(1)
  const search = useQuery({
    queryKey: [...qk.students(query), studentPage],
    queryFn: () => searchStudents(query, pageSize, studentPage),
    enabled: query.trim().length > 1,
  })

  const onLineError = (err: unknown, fallback: string) => {
    setNotice(problemDetail(err, fallback))
  }

  const add = useMutation({
    mutationFn: (studentId: string) => enrollStudents(courseId, [studentId]),
    onSuccess: (data) => {
      if (data?.award_failures && data.award_failures.length > 0) {
        setNotice('Enrolled, but the enrolment award was refused: ' + (data.award_failures[0]?.detail ?? 'unknown reason'))
      } else if (data?.awarded) {
        setNotice('Enrolled. The enrolment campaign paid this student.')
      } else {
        setNotice(null)
        snackbar.show('Student enrolled.')
      }
      void queryClient.invalidateQueries({ queryKey: qk.enrolled(courseId) })
      void queryClient.invalidateQueries({ queryKey: qk.coursesPrefix() })
    },
    onError: (err) => onLineError(err, 'The student could not be added. Try again.'),
  })

  const remove = useMutation({
    mutationFn: (studentId: string) =>
      removeEnrollment(courseId, studentId),
    onSuccess: () => {
      setNotice(null)
      snackbar.show('Enrolment removed.')
      setRemoving(null)
      void queryClient.invalidateQueries({ queryKey: qk.enrolled(courseId) })
    },
    onError: (err) => {
      if (!removing) onLineError(err, 'The student could not be removed. Try again.')
    },
  })

  const importPath = '/imports/enrollments?course_id=' + courseId
  const onRoster = new Set(enrolled.data?.students.map((s) => s.student_id) ?? [])

  if (courseId === 0) {
    return (
      <section>
        <BackLink to={source ?? '/admin/courses'}>Back to Courses</BackLink>
        <p className="mt-4 text-base text-ink">That course address is not valid.</p>
      </section>
    )
  }

  return (
    <section>
      <BackLink to={source ?? "/admin/courses"}>Back to Courses</BackLink>
      <h1 className="mt-3 text-xl">Enrolment</h1>
      <p className="mt-1 text-sub text-secondary">
        {enrolled.data ? `${enrolled.data.students.length} enrolled` : 'Loading roster'}
      </p>
      <div className="mt-4 flex flex-wrap gap-2">
        <TemplateLink kind="enrollments" />
        <ImportButton
          path={importPath}
          onDone={() => {
            void queryClient.invalidateQueries({ queryKey: qk.enrolled(courseId) })
            void queryClient.invalidateQueries({ queryKey: qk.coursesPrefix() })
          }}
        />
      </div>

      <div className="mt-6 max-w-search">
        <SearchField label="Search students" placeholder="Add by W-code or name" value={query}
          onQueryChange={value => { setQuery(value); setStudentPage(1) }} />
      </div>

      {notice ? (
        <p role={notice.startsWith('Enrolled.') ? 'status' : 'alert'} className={notice.startsWith('Enrolled.') ? 'text-tealdeep' : 'text-red'}>{notice}</p>
      ) : null}
      {queryGate(enrolled, 'enrolments')}
      {query.trim().length > 1 && queryGate(search, 'students')}
      {query.trim().length > 1 ? (
        <ul className="mt-3 max-w-[32rem] border-t border-line">
          {search.data?.students.map((student) => (
            <li key={student.student_id} className="flex items-center gap-3 border-b border-line py-2">
              <span className="min-w-0 flex-1 truncate text-base text-ink">{student.full_name}</span>
              <span className="num text-sub text-secondary">{student.wcode}</span>
              {onRoster.has(student.student_id) ? (
                <span className="text-sub text-secondary">Enrolled</span>
              ) : (
                <Button
                  variant="secondary"
                  size="xs"
                  className="shrink-0"
                  pending={add.isPending && add.variables === student.student_id}
                  pendingLabel="Adding"
                  onClick={() => add.mutate(student.student_id)}
                >
                  Add
                </Button>
              )}
            </li>
          ))}
          {search.data && search.data.students.length === 0 ? (
            <li className="py-3 text-sub text-secondary">No student matches “{query}”.</li>
          ) : null}
        </ul>
      ) : null}

      {query.trim().length >= 2 && <Pagination page={studentPage} onPage={setStudentPage} total={search.data?.total} />}

      <LocalList rows={enrolled.data?.students ?? []} label="Search enrolments" placeholder="Enrolled name or W-code"
        text={row => `${row.full_name} ${row.wcode}`}>{visible => (
        <ul className="mt-8 border-t border-line">
          {visible.map((student) => (
            <li key={student.student_id} className="flex items-center gap-3 border-b border-line py-2.5">
              <span className="min-w-0 flex-1 truncate text-base text-ink">{student.full_name}</span>
              <span className="num text-sub text-secondary">{student.wcode}</span>
              <span className="w-20 shrink-0 text-right text-sub text-secondary">
                <span className="num text-ink">{student.balance}</span> pts
              </span>
              {canViewLedger && <TextLink state={linkState} to={`/students/${student.student_id}`} className="shrink-0">
                Ledger
              </TextLink>}
              <Button variant="dangerQuiet" size="xs" className="shrink-0" onClick={() => setRemoving(student)}>
                Remove
              </Button>
            </li>
          ))}
          {enrolled.data && enrolled.data.students.length === 0 ? (
            <li className="py-8 text-base text-ink">Nobody is enrolled yet.</li>
          ) : null}
        </ul>
      )}</LocalList>

      {removing ? (
        <ConfirmDialog
          open
          title={`Remove ${removing.full_name} from this course?`}
          description="Their points and history stay on the ledger; they just leave this roster."
          confirmLabel="Remove student"
          busy={remove.isPending}
          error={remove.isError ? problemDetail(remove.error, 'The student could not be removed. Try again.') : null}
          onConfirm={() => remove.mutate(removing.student_id)}
          onClose={() => setRemoving(null)}
        />
      ) : null}
    </section>
  )
}


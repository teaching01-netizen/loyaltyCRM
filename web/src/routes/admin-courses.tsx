import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, put, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Campaign, CourseCampaignLinks, CourseRow, Student, TeacherOption } from '../shared/api/types'
import { formatDate } from '../shared/format'
import { Checkbox, ConfirmDialog, Field, FormActions, FormError, Select, TextArea, TextInput } from '../shared/ui/form'

// The course form. It is the one screen that generates work: picking an
// attendance campaign and a class count creates the class rows, which is why
// those two sit together and nothing else on the form does.
export function AdminCoursesRoute() {
  const [editing, setEditing] = useState<CourseRow | null>(null)
  const [creating, setCreating] = useState(false)
  const [archiving, setArchiving] = useState<CourseRow | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const queryClient = useQueryClient()

  const courses = useQuery({
    queryKey: qk.courses('admin'),
    queryFn: () => api<{ courses: CourseRow[] }>('/courses?include_archived=true'),
  })

  const toggle = useMutation({
    mutationFn: ({ id, active }: { id: number; active: boolean }) =>
      api(`/courses/${id}`, { method: 'PATCH', body: JSON.stringify({ is_active: active }) }),
    onSuccess: () => {
      setNotice(null)
      setArchiving(null)
      void queryClient.invalidateQueries({ queryKey: ['courses'] })
    },
    onError: (err) => {
      setNotice(err instanceof ProblemError ? err.problem.detail : 'The course could not be updated. Try again.')
    },
  })

  return (
    <section>
      <div className="flex items-baseline justify-between gap-4">
        <div>
          <h1 className="text-xl">Courses</h1>
          <p className="mt-1 text-sub text-muted">
            {courses.data
              ? `${courses.data.courses.length} ${courses.data.courses.length === 1 ? 'course' : 'courses'}`
              : 'Loading courses'}
          </p>
        </div>
        <button
          type="button"
          onClick={() => {
            setCreating(true)
            setEditing(null)
          }}
          className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface"
        >
          New course
        </button>
      </div>

      {creating || editing ? (
        <CourseForm
          course={editing}
          onDone={() => {
            setCreating(false)
            setEditing(null)
          }}
        />
      ) : null}

      {notice ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {notice}
        </p>
      ) : null}
      <div className="mt-6 border-t border-line">
        {courses.data?.courses.map((course) => (
          <div key={course.course_id} className="flex items-center gap-4 border-b border-line py-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-base font-medium text-ink">
                {course.name}
                {!course.is_active ? <span className="ml-2 text-sub text-muted">Archived</span> : null}
              </p>
              <p className="mt-0.5 text-sub text-muted">
                {formatDate(course.cycle_start)} to {formatDate(course.cycle_end)} ·{' '}
                <span className="num">{course.enrolled}</span> enrolled
              </p>
            </div>

            {course.is_active && (course.live_session_id || course.next_session_id) ? (
              <Link
                to={`/rooms/${course.live_session_id ?? course.next_session_id}`}
                className="shrink-0 text-sub text-tealdeep"
              >
                Open room
              </Link>
            ) : null}

            <Link to={`/admin/courses/${course.course_id}/enrol`} className="shrink-0 text-sub text-muted">
              Enrol
            </Link>

            <button
              type="button"
              onClick={() => {
                setEditing(course)
                setCreating(false)
              }}
              className="shrink-0 text-sub text-muted hover:text-ink"
            >
              Edit
            </button>

            <button
              type="button"
              onClick={() =>
                course.is_active
                  ? setArchiving(course)
                  : toggle.mutate({ id: course.course_id, active: true })
              }
              className={['shrink-0 text-sub', course.is_active ? 'text-red' : 'text-tealdeep'].join(' ')}
            >
              {course.is_active ? 'Archive' : 'Restore'}
            </button>
          </div>
        ))}

        {courses.data && courses.data.courses.length === 0 ? (
          <p className="py-10 text-base text-ink">No courses yet. Create the first one.</p>
        ) : null}
      </div>

      {archiving ? (
        <ConfirmDialog
          open
          title={`Archive ${archiving.name}?`}
          description="Students can no longer see this course. Enrolments and history are kept, and it can be restored."
          confirmLabel="Archive course"
          busy={toggle.isPending}
          onConfirm={() => toggle.mutate({ id: archiving.course_id, active: false })}
          onClose={() => setArchiving(null)}
        />
      ) : null}
    </section>
  )
}

function CourseForm({ course, onDone }: { course: CourseRow | null; onDone: () => void }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const campaigns = useQuery({
    queryKey: qk.campaigns(''),
    queryFn: () => api<{ campaigns: Campaign[] }>('/campaigns'),
  })

  const teachers = useQuery({
    queryKey: qk.teachers(),
    queryFn: () => api<{ teachers: TeacherOption[] }>('/teachers'),
  })

  // The campaigns this course already links to, so Edit opens showing the
  // truth instead of None. Applied once: a refetch must not overwrite a
  // choice the coordinator has already made in the form.
  const links = useQuery({
    queryKey: qk.courseCampaigns(course?.course_id ?? 0),
    queryFn: () => api<CourseCampaignLinks>(`/courses/${course!.course_id}/campaigns`),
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
  const [teacher, setTeacher] = useState(course?.teacher_id ?? '')
  const [classCount, setClassCount] = useState(course ? '0' : '10')
  const [active, setActive] = useState(course?.is_active ?? true)
  const [error, setError] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const preselected = useRef(false)
  useEffect(() => {
    if (!course || !links.data || preselected.current) {
      return
    }
    preselected.current = true
    setAttendance(links.data.attendance_campaign_id ? String(links.data.attendance_campaign_id) : '')
    setEnrollment(links.data.enrollment_campaign_id ? String(links.data.enrollment_campaign_id) : '')
  }, [course, links.data])

  const attendanceCampaigns = campaigns.data?.campaigns.filter((c) => c.kind === 'attendance') ?? []
  const enrollmentCampaigns = campaigns.data?.campaigns.filter((c) => c.kind === 'enrollment') ?? []

  const save = useMutation<{ course_id: number } | void>({
    mutationFn: () => {
      const body = {
        name,
        detail,
        image_url: imageUrl,
        teacher_id: teacher ? teacher : null,
        cycle_start: start,
        cycle_end: end,
        is_active: active,
        limit_participation_points: limit ? Number(limit) : null,
        enrollment_campaign_id: enrollment ? Number(enrollment) : null,
        attendance_campaign_id: attendance ? Number(attendance) : null,
        // On edit, None in a picker means "remove this link"; on create
        // there is no link to remove and the flags stay off.
        clear_enrollment_campaign: !!course && enrollment === '',
        clear_attendance_campaign: !!course && attendance === '',
        class_count: Number(classCount),
      }
      return course
        ? put<void>(`/courses/${course.course_id}`, body)
        : post<{ course_id: number }>('/courses', body)
    },
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: ['courses'] })
      onDone()
      if (result) {
        navigate(`/admin/courses/${result.course_id}/enrol`)
      }
    },
    onError: (err) => {
      if (err instanceof ProblemError) {
        setFieldErrors(err.fields)
        setError(err.problem.detail)
        return
      }
      setError('The course could not be saved. Try again.')
    },
  })

  return (
    <form
      className="mt-6 rounded-lg border border-line bg-surface p-6"
      onSubmit={(event) => {
        event.preventDefault()
        setError(null)
        setFieldErrors({})
        save.mutate()
      }}
    >
      <h2 className="text-md font-semibold text-ink">{course ? 'Edit course' : 'New course'}</h2>

      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <div className="md:col-span-2">
          <Field label="Name" error={fieldErrors.name}>
            {(id, invalid) => (
              <TextInput id={id} invalid={invalid} value={name} onChange={(e) => setName(e.target.value)} />
            )}
          </Field>
        </div>

        <div className="md:col-span-2">
          <Field label="Detail" helper="Optional. One or two sentences for the student catalogue.">
            {(id) => <TextArea id={id} value={detail} onChange={(e) => setDetail(e.target.value)} />}
          </Field>
        </div>

        <div className="md:col-span-2">
          <Field label="Image URL" helper="Optional. Link to the course image." error={fieldErrors.image_url}>
            {(id, invalid) => (
              <TextInput id={id} invalid={invalid} value={imageUrl} onChange={(e) => setImageUrl(e.target.value)} />
            )}
          </Field>
        </div>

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

        <Field label="Attendance campaign" error={fieldErrors.attendance_campaign_id}>
          {(id, invalid) => (
            <Select
              id={id}
              invalid={invalid}
              value={attendance}
              onChange={(e) => setAttendance(e.target.value)}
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

        <Field label="Enrolment campaign" error={fieldErrors.enrollment_campaign_id}>
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={enrollment} onChange={(e) => setEnrollment(e.target.value)}>
              <option value="">None</option>
              {enrollmentCampaigns.map((c) => (
                <option key={c.campaign_id} value={c.campaign_id}>
                  {c.name} · {c.points} points
                </option>
              ))}
            </Select>
          )}
        </Field>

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

        <div className="flex items-end">
          <Checkbox label="Active" checked={active} onChange={setActive} />
        </div>
      </div>

      <div className="mt-6 space-y-4">
        <FormError message={error} />
        <FormActions
          submitLabel={course ? 'Save course' : 'Create course'}
          busy={save.isPending}
          disabled={!!course && links.isPending}
          onCancel={onDone}
        />
      </div>
    </form>
  )
}

// EnrolRoute is the roster screen: search, add, remove.
export function EnrolRoute() {
  const courseId = Number(useParams().courseId)
  const queryClient = useQueryClient()
  const [query, setQuery] = useState('')
  const [removing, setRemoving] = useState<Student | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const enrolled = useQuery({
    queryKey: qk.enrolled(courseId),
    queryFn: () => api<{ students: Student[] }>(`/courses/${courseId}/enrollments`),
    enabled: Number.isFinite(courseId),
  })

  const search = useQuery({
    queryKey: qk.students(query),
    queryFn: () => api<{ students: Student[] }>(`/students?q=${encodeURIComponent(query)}`),
    enabled: query.trim().length > 1,
  })

  const onLineError = (err: unknown, fallback: string) => {
    setNotice(err instanceof ProblemError ? err.problem.detail : fallback)
  }

  const add = useMutation({
    mutationFn: (studentId: string) => post(`/courses/${courseId}/enrollments`, { student_ids: [studentId] }),
    onSuccess: () => {
      setNotice(null)
      void queryClient.invalidateQueries({ queryKey: qk.enrolled(courseId) })
      void queryClient.invalidateQueries({ queryKey: ['courses'] })
    },
    onError: (err) => onLineError(err, 'The student could not be added. Try again.'),
  })

  const remove = useMutation({
    mutationFn: (studentId: string) =>
      api(`/courses/${courseId}/enrollments/${studentId}`, { method: 'DELETE' }),
    onSuccess: () => {
      setNotice(null)
      setRemoving(null)
      void queryClient.invalidateQueries({ queryKey: qk.enrolled(courseId) })
    },
    onError: (err) => onLineError(err, 'The student could not be removed. Try again.'),
  })

  const onRoster = new Set(enrolled.data?.students.map((s) => s.student_id) ?? [])

  return (
    <section>
      <Link to="/admin/courses" className="text-sub text-tealdeep">
        Courses
      </Link>
      <h1 className="mt-3 text-xl">Enrolment</h1>
      <p className="mt-1 text-sub text-muted">
        {enrolled.data ? `${enrolled.data.students.length} enrolled` : 'Loading roster'}
      </p>

      <label className="mt-6 block">
        <span className="sr-only">Search students</span>
        <input
          type="search"
          placeholder="Add by W-code or name"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-10 w-full max-w-[24rem] rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        />
      </label>

      {notice ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {notice}
        </p>
      ) : null}
      {query.trim().length > 1 ? (
        <ul className="mt-3 max-w-[32rem] border-t border-line">
          {search.data?.students.map((student) => (
            <li key={student.student_id} className="flex items-center gap-3 border-b border-line py-2">
              <span className="min-w-0 flex-1 truncate text-base text-ink">{student.full_name}</span>
              <span className="num text-sub text-muted">{student.wcode}</span>
              {onRoster.has(student.student_id) ? (
                <span className="text-sub text-muted">Enrolled</span>
              ) : (
                <button
                  type="button"
                  onClick={() => add.mutate(student.student_id)}
                  disabled={add.isPending && add.variables === student.student_id}
                  className="text-sub text-tealdeep disabled:opacity-60"
                >
                  Add
                </button>
              )}
            </li>
          ))}
          {search.data && search.data.students.length === 0 ? (
            <li className="py-3 text-sub text-muted">No student matches “{query}”.</li>
          ) : null}
        </ul>
      ) : null}

      <ul className="mt-8 border-t border-line">
        {enrolled.data?.students.map((student) => (
          <li key={student.student_id} className="flex items-center gap-3 border-b border-line py-2.5">
            <span className="min-w-0 flex-1 truncate text-base text-ink">{student.full_name}</span>
            <span className="num text-sub text-muted">{student.wcode}</span>
            <span className="w-20 shrink-0 text-right text-sub text-muted">
              <span className="num text-ink">{student.balance}</span> pts
            </span>
            <Link to={`/students/${student.student_id}`} className="shrink-0 text-sub text-tealdeep">
              Ledger
            </Link>
            <button
              type="button"
              onClick={() => setRemoving(student)}
              className="shrink-0 text-sub text-red"
            >
              Remove
            </button>
          </li>
        ))}
        {enrolled.data && enrolled.data.students.length === 0 ? (
          <li className="py-8 text-base text-ink">Nobody is enrolled yet.</li>
        ) : null}
      </ul>

      {removing ? (
        <ConfirmDialog
          open
          title={`Remove ${removing.full_name} from this course?`}
          description="Their points and history stay on the ledger; they just leave this roster."
          confirmLabel="Remove student"
          busy={remove.isPending}
          onConfirm={() => remove.mutate(removing.student_id)}
          onClose={() => setRemoving(null)}
        />
      ) : null}
    </section>
  )
}


import { snackbar } from '../shared/snackbar'
import { meQuery } from '../shared/api/ops/session'
import { useFilter, useListContext } from '../shared/use-filter'
import { queryGate } from '../shared/ui/async'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { Link } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { createStudent, reactivateStudent, searchStudents, terminateStudent, updateStudent } from '../shared/api/ops/students'
import { qk } from '../shared/api/keys'
import type { Student, StudentDraft } from '../shared/api/types'
import { ConfirmDialog, Field, FormActions, FormError, SearchField, TextInput, useEntityForm } from '../shared/ui/form'
import { Button } from '../shared/ui/button'
import { BottomDialog } from '../shared/ui/dialog'
import { ChevronRight } from '../shared/ui/icons'
import { ImportButton, TemplateLink } from '../shared/ui/file-controls'
import { formatDate } from '../shared/format'

export function AdminStudentsRoute() {
  const { linkState } = useListContext()
  const allowed = useQuery(meQuery).data?.permissions.includes('point') ?? false
  const [query, setQuery] = useFilter('query')
  const [expanded, setExpanded] = useFilter('moreStudents')
  const limit = expanded === '1' ? 50 : 20
  const [editing, setEditing] = useState<Student | null>(null)
  const [creating, setCreating] = useState(false)
  const [terminating, setTerminating] = useState<Student | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [formPending, setFormPending] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const queryClient = useQueryClient()

  const formOpen = creating || editing !== null
  const closeForm = () => {
    setCreating(false)
    setEditing(null)
    setFormPending(false)
  }

  const students = useQuery({
    queryKey: [...qk.students(query), limit],
    queryFn: () => searchStudents(query, Math.min(limit + 1, 50)),
    placeholderData: keepPreviousData,
  })

  const terminate = useMutation({
    mutationFn: (id: string) => terminateStudent(id),
    onSuccess: () => {
      setNotice(null)
      snackbar.show('Student terminated.')
      setTerminating(null)
      void queryClient.invalidateQueries({ queryKey: qk.studentsPrefix() })
    },
    onError: (err) => {
      // While the terminate dialog is open it carries the error itself.
      if (!terminating) setNotice(problemDetail(err, 'The student could not be terminated. Try again.'))
    },
  })

  const reactivate = useMutation({
    mutationFn: (id: string) => reactivateStudent(id),
    onSuccess: () => {
      setNotice(null)
      snackbar.show('Student reactivated.')
      void queryClient.invalidateQueries({ queryKey: qk.studentsPrefix() })
    },
    onError: (err) => {
      setNotice(problemDetail(err, 'The student could not be reactivated. Try again.'))
    },
  })

  return (
    <section>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl">Students</h1>
          {queryGate(students, 'students')}
          <p className="mt-1 text-sub text-secondary">Search by W-code, name or nickname.</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <TemplateLink kind="students" />
          <ImportButton path="/imports/students" onDone={() => void queryClient.invalidateQueries({ queryKey: qk.studentsPrefix() })} />
          <Button
            variant="primary" size="sm"
            onClick={() => {
              setCreating(true)
              setEditing(null)
              setFormPending(false)
            }}
          >
            New student
          </Button>
        </div>
      </div>

      <div className="mt-6 max-w-search">
        <SearchField label="Search students" value={query} onQueryChange={value => setQuery(value, ['moreStudents'])} placeholder="W240567 or Payton" />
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
          title={editing ? 'Edit student' : 'New student'}
          onOpenAutoFocus={(event) => {
            event.preventDefault()
            formRef.current?.querySelector<HTMLInputElement>('[data-first-field]')?.focus()
          }}
        >
          <StudentForm
            key={editing?.student_id ?? 'new'}
            student={editing}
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
      {students.isPlaceholderData && <p role="status">Updating students…</p>}
      <ul className="staff-list student-directory mt-6" aria-busy={students.isPlaceholderData} inert={students.isPlaceholderData || undefined}>
        {students.data?.students.slice(0, limit).map((student) => (
          <li
            key={student.student_id}
            className="group relative flex items-center gap-3 border-b border-line py-2.5 transition-[color,background-color,border-color,opacity,transform] duration-140 hover:bg-subtle"
          >
            {/* Whole row navigates to the ledger (chevron disclosure);
                the name link stretches across the row and the actions
                sit above it as separate controls. */}
            <div className="min-w-0 flex-1">
              {allowed ? <Link state={linkState}
                to={`/students/${student.student_id}`}
                className="block truncate text-base text-ink after:absolute after:inset-0 after:content-[''] group-hover:underline focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-tealdeep"
              >
                {student.full_name}
              </Link> : <p>{student.full_name}</p>}
              <p className="mt-0.5 text-sub text-secondary">
                <span className="num">{student.wcode}</span>
                {student.school ? ` · ${student.school}` : ' · No school'}
              </p>
              <p className="mt-0.5 truncate text-sub text-secondary">
                Mobile phone: <span className="num">{student.phone || '—'}</span> · Parent phone:{' '}
                <span className="num">{student.parent_phone || '—'}</span>
              </p>
              <p className="mt-0.5 truncate text-sub text-secondary">
                {studentStatus(student)} · {studentExpiresLabel(student)}
              </p>
            </div>
            <span className="hidden w-16 shrink-0 text-right text-sub text-secondary md:block">
              <span className="num text-ink">{student.balance}</span> pts
            </span>
            {allowed && <ChevronRight className="h-4 w-4 shrink-0 text-muted" />}
            <Button
              variant="secondary"
              size="xs"
              className="relative z-10 shrink-0"
              onClick={() => {
                setEditing(student)
                setCreating(false)
                setFormPending(false)
              }}
            >
              Edit
            </Button>
            {student.is_active ? (
              <Button variant="dangerQuiet" size="xs" className="relative z-10 shrink-0" onClick={() => setTerminating(student)}>
                Terminate
              </Button>
            ) : (
              <Button
                variant="secondary"
                size="xs"
                className="relative z-10 shrink-0"
                pending={reactivate.isPending && reactivate.variables === student.student_id}
                pendingLabel="Working…"
                onClick={() => reactivate.mutate(student.student_id)}
              >
                Reactivate
              </Button>
            )}
          </li>
        ))}

        {students.data && students.data.students.length === 0 ? (
          <li className="py-10 text-base text-ink">
            {query ? `No student matches “${query}”.` : 'Search for a student to begin.'}
          </li>
        ) : null}
      </ul>
      {students.data && students.data.students.length > limit && (
        <Button className="mt-4" size="sm" variant="secondary" pending={students.isFetching}
          pendingLabel="Loading…" onClick={() => setExpanded('1')}>Show up to 50 matches</Button>
      )}
      {students.data?.students.length === 50 && <p role="status">Showing up to 50 matches. Search by W-code to find another student.</p>}
      {terminating ? (
        <ConfirmDialog
          open
          title={`Terminate ${terminating.full_name}?`}
          description={`${terminating.wcode} · This account will be deactivated and signed out everywhere. Points and history are kept. You can reactivate the account later.`}
          confirmLabel="Terminate student"
          busy={terminate.isPending}
          error={terminate.isError ? problemDetail(terminate.error, 'The student could not be terminated. Try again.') : null}
          onConfirm={() => terminate.mutate(terminating.student_id)}
          onClose={() => setTerminating(null)}
        />
      ) : null}
    </section>
  )
}

// The source list separates Status, Terminate Status and Expired Date;
// here one status word carries them: terminated wins (termination clears
// the expiry), then a past expiry reads Expired, otherwise Active.
function studentStatus(student: Student): string {
  if (!student.is_active) return 'Terminated'
  if (student.expires_at && new Date(student.expires_at).getTime() <= Date.now()) return 'Expired'
  return 'Active'
}

function studentExpiresLabel(student: Student): string {
  if (!student.expires_at) return 'No expiry date'
  return `Expired date: ${formatDate(student.expires_at.slice(0, 10)) || student.expires_at}`
}

function StudentForm({
  student,
  formRef,
  onPendingChange,
  onDone,
}: {
  student: Student | null
  formRef: RefObject<HTMLFormElement | null>
  onPendingChange: (pending: boolean) => void
  onDone: () => void
}) {
  const queryClient = useQueryClient()
  const [wcode, setWcode] = useState(student?.wcode ?? '')
  const [first, setFirst] = useState(student?.first_name_en ?? '')
  const [last, setLast] = useState(student?.last_name_en ?? '')
  const [nickname, setNickname] = useState(student?.nickname ?? '')
  const [school, setSchool] = useState(student?.school ?? '')
  // Phones are masked in the DTO (SEC-002) and never round-trip: blank
  // keeps the current number, a typed ten digits replaces it (and signs
  // the student's devices out server-side).
  const [phone, setPhone] = useState('')
  const [parentPhone, setParentPhone] = useState('')

  const { error, fields, submit, pending } = useEntityForm({
    submit: async () => {
      const body: StudentDraft = {
        wcode,
        first_name_en: first,
        last_name_en: last,
        nickname,
        school,
        phone,
        parent_phone: parentPhone,
        avatar_url: student?.avatar_url ?? '',
      }
      return student ? updateStudent(student.student_id, body) : createStudent(body)
    },
    fallback: 'The student could not be saved. Try again.',
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.studentsPrefix() })
      snackbar.show('Student saved.')
      onDone()
    },
  })

  useEffect(() => {
    onPendingChange(pending)
  }, [pending, onPendingChange])

  return (
    <form ref={formRef} onSubmit={submit}>

      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <Field label="W-code" helper="W and six digits." error={fields.wcode}>
          {(id, invalid) => (
            <TextInput data-first-field id={id} invalid={invalid} value={wcode} onChange={(e) => setWcode(e.target.value)} />
          )}
        </Field>

        <Field label="First name" error={fields.first_name_en}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={first} onChange={(e) => setFirst(e.target.value)} />
          )}
        </Field>

        <Field label="Last name" error={fields.last_name_en}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={last} onChange={(e) => setLast(e.target.value)} />
          )}
        </Field>

        <Field label="Nickname" error={fields.nickname}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={nickname} onChange={(e) => setNickname(e.target.value)} />
          )}
        </Field>

        <Field label="Phone" helper={student ? `Leave blank to keep ${student.phone || 'the current number'}.` : 'Ten digits.'} error={fields.phone}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={phone} onChange={(e) => setPhone(e.target.value)} />
          )}
        </Field>

        <Field label="Parent phone" helper={student ? `Leave blank to keep ${student.parent_phone || 'the current number'}.` : 'Ten digits, or blank.'} error={fields.parent_phone}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={parentPhone} onChange={(e) => setParentPhone(e.target.value)} />
          )}
        </Field>

        <Field label="School" error={fields.school}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={school} onChange={(e) => setSchool(e.target.value)} />
          )}
        </Field>
      </div>

      <div className="mt-6 space-y-4">
        <FormError message={error} />
        <FormActions
          submitLabel={student ? 'Save student' : 'Create student'}
          busy={pending}
        />
      </div>
    </form>
  )
}



import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, put, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Student, StudentDraft } from '../shared/api/types'
import { ConfirmDialog, Field, FormActions, FormError, TextInput } from '../shared/ui/form'

// Students is search-first. 2,695 rows is a report, not a screen, so the page
// starts empty and asks for a name or a W-code.
export function AdminStudentsRoute() {
  const [query, setQuery] = useState('')
  const [editing, setEditing] = useState<Student | null>(null)
  const [creating, setCreating] = useState(false)
  const [terminating, setTerminating] = useState<Student | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const queryClient = useQueryClient()

  const students = useQuery({
    queryKey: qk.students(query),
    queryFn: () => api<{ students: Student[] }>(`/students?q=${encodeURIComponent(query)}&limit=20`),
  })

  const terminate = useMutation({
    mutationFn: (id: string) => post(`/students/${id}/terminate`),
    onSuccess: () => {
      setNotice(null)
      setTerminating(null)
      void queryClient.invalidateQueries({ queryKey: ['students'] })
    },
    onError: (err) => {
      setNotice(err instanceof ProblemError ? err.problem.detail : 'The student could not be terminated. Try again.')
    },
  })

  const reactivate = useMutation({
    mutationFn: (id: string) => post(`/students/${id}/reactivate`),
    onSuccess: () => {
      setNotice(null)
      void queryClient.invalidateQueries({ queryKey: ['students'] })
    },
    onError: (err) => {
      setNotice(err instanceof ProblemError ? err.problem.detail : 'The student could not be reactivated. Try again.')
    },
  })

  return (
    <section>
      <div className="flex items-baseline justify-between gap-4">
        <div>
          <h1 className="text-xl">Students</h1>
          <p className="mt-1 text-sub text-muted">Search by W-code, name or nickname.</p>
        </div>
        <button
          type="button"
          onClick={() => {
            setCreating(true)
            setEditing(null)
          }}
          className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface"
        >
          New student
        </button>
      </div>

      <label className="mt-6 block">
        <span className="sr-only">Search students</span>
        <input
          type="search"
          placeholder="W240567 or Payton"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-10 w-full max-w-[24rem] rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        />
      </label>

      {creating || editing ? (
        <StudentForm
          student={editing}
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
      <ul className="mt-6 border-t border-line">
        {students.data?.students.map((student) => (
          <li key={student.student_id} className="flex items-center gap-3 border-b border-line py-2.5">
            <span className="min-w-0 flex-1 truncate text-base text-ink">
              {student.full_name}
              {!student.is_active ? <span className="ml-2 text-sub text-muted">Terminated</span> : null}
            </span>
            <span className="num shrink-0 text-sub text-muted">{student.wcode}</span>
            <span className="w-16 shrink-0 text-right text-sub text-muted">
              <span className="num text-ink">{student.balance}</span> pts
            </span>
            <Link to={`/students/${student.student_id}`} className="shrink-0 text-sub text-tealdeep">
              Ledger
            </Link>
            <button
              type="button"
              onClick={() => {
                setEditing(student)
                setCreating(false)
              }}
              className="shrink-0 text-sub text-muted hover:text-ink"
            >
              Edit
            </button>
            {student.is_active ? (
              <button
                type="button"
                onClick={() => setTerminating(student)}
                className="shrink-0 text-sub text-red"
              >
                Terminate
              </button>
            ) : (
              <button
                type="button"
                onClick={() => reactivate.mutate(student.student_id)}
                disabled={reactivate.isPending && reactivate.variables === student.student_id}
                className="shrink-0 text-sub text-tealdeep disabled:opacity-60"
              >
                Reactivate
              </button>
            )}
          </li>
        ))}

        {students.data && students.data.students.length === 0 ? (
          <li className="py-10 text-base text-ink">
            {query ? `No student matches “${query}”.` : 'Search for a student to begin.'}
          </li>
        ) : null}
      </ul>
      {terminating ? (
        <ConfirmDialog
          open
          title={`Terminate ${terminating.full_name}?`}
          description="The student account is deactivated and signed out everywhere. Points and history are kept, and the account can be reactivated."
          confirmLabel="Terminate student"
          busy={terminate.isPending}
          onConfirm={() => terminate.mutate(terminating.student_id)}
          onClose={() => setTerminating(null)}
        />
      ) : null}
    </section>
  )
}

function StudentForm({ student, onDone }: { student: Student | null; onDone: () => void }) {
  const queryClient = useQueryClient()
  const [wcode, setWcode] = useState(student?.wcode ?? '')
  const [first, setFirst] = useState(student?.first_name_en ?? '')
  const [last, setLast] = useState(student?.last_name_en ?? '')
  const [nickname, setNickname] = useState(student?.nickname ?? '')
  const [school, setSchool] = useState(student?.school ?? '')
  const [phone, setPhone] = useState(student?.phone ?? '')
  const [parentPhone, setParentPhone] = useState(student?.parent_phone ?? '')
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: () => {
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
      return student ? put(`/students/${student.student_id}`, body) : post('/students', body)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['students'] })
      onDone()
    },
    onError: (err) => {
      if (err instanceof ProblemError) {
        setFields(err.fields)
        setError(err.problem.detail)
        return
      }
      setError('The student could not be saved. Try again.')
    },
  })

  return (
    <form
      className="mt-6 rounded-lg border border-line bg-surface p-6"
      onSubmit={(event) => {
        event.preventDefault()
        setError(null)
        setFields({})
        save.mutate()
      }}
    >
      <h2 className="text-md font-semibold text-ink">{student ? 'Edit student' : 'New student'}</h2>

      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <Field label="W-code" helper="W and six digits." error={fields.wcode}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={wcode} onChange={(e) => setWcode(e.target.value)} />
          )}
        </Field>

        <Field label="Nickname" error={fields.nickname}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={nickname} onChange={(e) => setNickname(e.target.value)} />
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

        <Field label="School" error={fields.school}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={school} onChange={(e) => setSchool(e.target.value)} />
          )}
        </Field>

        <div />

        <Field label="Phone" helper="Ten digits, or blank." error={fields.phone}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={phone} onChange={(e) => setPhone(e.target.value)} />
          )}
        </Field>

        <Field label="Parent phone" helper="Ten digits, or blank." error={fields.parent_phone}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={parentPhone} onChange={(e) => setParentPhone(e.target.value)} />
          )}
        </Field>
      </div>

      <div className="mt-6 space-y-4">
        <FormError message={error} />
        <FormActions submitLabel={student ? 'Save student' : 'Create student'} busy={save.isPending} onCancel={onDone} />
      </div>
    </form>
  )
}



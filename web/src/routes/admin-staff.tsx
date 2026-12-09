import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Me, Permission, RoleRow } from '../shared/api/types'
import { ConfirmDialog, Field, FormActions, FormError, Select, TextInput } from '../shared/ui/form'

export type StaffRow = {
  user_id: string
  email: string
  full_name: string
  role_id: number
  role: string
  permissions: Permission[]
  is_active: boolean
  created_at: string
}

// Staff is the account list, role assignment and deactivation. It is the narrow
// surface: an administrator's job here is who may do what, not how it is done.
export function AdminStaffRoute() {
  const queryClient = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [deactivating, setDeactivating] = useState<StaffRow | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const me = useQuery({ queryKey: qk.me(), queryFn: () => api<Me>('/auth/me') })
  const staff = useQuery({
    queryKey: qk.staff(),
    queryFn: () => api<{ staff: StaffRow[]; roles: RoleRow[] }>('/staff'),
  })

  const roles = staff.data?.roles ?? []

  const patch = useMutation({
    mutationFn: ({ id, body }: { id: string; body: Record<string, unknown> }) =>
      api(`/staff/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
    onSuccess: () => {
      setNotice(null)
      setDeactivating(null)
      void queryClient.invalidateQueries({ queryKey: qk.staff() })
    },
    onError: (err) => {
      setNotice(err instanceof ProblemError ? err.problem.detail : 'The account could not be updated. Try again.')
    },
  })

  return (
    <section>
      <div className="flex items-baseline justify-between gap-4">
        <div>
          <h1 className="text-xl">Staff</h1>
          <p className="mt-1 text-sub text-muted">Accounts and the role each one holds.</p>
        </div>
        <button
          type="button"
          onClick={() => setCreating(true)}
          className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface"
        >
          New account
        </button>
      </div>

      {creating ? <StaffForm roles={roles} onDone={() => setCreating(false)} /> : null}

      {notice ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {notice}
        </p>
      ) : null}
      <ul className="mt-6 border-t border-line">
        {staff.data?.staff.map((row) => {
          const isSelf = row.user_id === me.data?.user_id
          return (
            <li key={row.user_id} className="flex flex-wrap items-center gap-3 border-b border-line py-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-base font-medium text-ink">
                  {row.full_name}
                  {isSelf ? <span className="ml-2 text-sub text-muted">You</span> : null}
                </p>
                <p className="truncate text-sub text-muted">{row.email}</p>
              </div>

              <label className="sr-only" htmlFor={`role-${row.user_id}`}>
                Role for {row.full_name}
              </label>
              <select
                id={`role-${row.user_id}`}
                value={row.role_id}
                disabled={isSelf}
                onChange={(e) => patch.mutate({ id: row.user_id, body: { role_id: Number(e.target.value) } })}
                className="h-8 rounded-md border border-line bg-surface px-2 text-sub text-ink outline-none focus:border-tealdeep disabled:opacity-60"
              >
                {roles.map((role) => (
                  <option key={role.role_id} value={role.role_id}>
                    {role.name}
                  </option>
                ))}
              </select>

              <p className="w-20 shrink-0 text-right text-sub text-muted">
                {row.is_active ? 'Active' : 'Off'}
              </p>

              <button
                type="button"
                disabled={isSelf}
                onClick={() =>
                  row.is_active
                    ? setDeactivating(row)
                    : patch.mutate({ id: row.user_id, body: { is_active: true } })
                }
                className={[
                  'shrink-0 text-sub disabled:opacity-40',
                  row.is_active ? 'text-red' : 'text-tealdeep',
                ].join(' ')}
              >
                {row.is_active ? 'Deactivate' : 'Activate'}
              </button>
            </li>
          )
        })}
      </ul>

      {staff.data && staff.data.staff.length === 0 ? (
        <p className="mt-8 text-base text-ink">No accounts yet.</p>
      ) : null}

      {deactivating ? (
        <ConfirmDialog
          open
          title={`Deactivate ${deactivating.full_name}?`}
          description="They are signed out and cannot sign in until the account is reactivated."
          confirmLabel="Deactivate account"
          busy={patch.isPending}
          onConfirm={() => patch.mutate({ id: deactivating.user_id, body: { is_active: false } })}
          onClose={() => setDeactivating(null)}
        />
      ) : null}
    </section>
  )
}

function StaffForm({ roles, onDone }: { roles: RoleRow[]; onDone: () => void }) {
  const queryClient = useQueryClient()
  const [email, setEmail] = useState('')
  const [fullName, setFullName] = useState('')
  const [password, setPassword] = useState('')
  const [roleID, setRoleID] = useState(String(roles[0]?.role_id ?? ''))
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: () => post('/staff', { email, full_name: fullName, password, role_id: Number(roleID) }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.staff() })
      onDone()
    },
    onError: (err) => {
      if (err instanceof ProblemError) {
        setFields(err.fields)
        setError(err.problem.detail)
        return
      }
      setError('The account could not be created. Try again.')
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
      <h2 className="text-md font-semibold text-ink">New account</h2>

      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <Field label="Full name" error={fields.full_name}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={fullName} onChange={(e) => setFullName(e.target.value)} />
          )}
        </Field>

        <Field label="Email" error={fields.email}>
          {(id, invalid) => (
            <TextInput
              id={id}
              invalid={invalid}
              type="email"
              autoComplete="off"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
          )}
        </Field>

        <Field label="Temporary password" helper="At least 10 characters. The person changes it after signing in." error={fields.password}>
          {(id, invalid) => (
            <TextInput
              id={id}
              invalid={invalid}
              type="password"
              autoComplete="new-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          )}
        </Field>

        <Field label="Role" error={fields.role_id}>
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={roleID} onChange={(e) => setRoleID(e.target.value)}>
              {roles.map((role) => (
                <option key={role.role_id} value={role.role_id}>
                  {role.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>

      <div className="mt-6 space-y-4">
        <FormError message={error} />
        <FormActions submitLabel="Create account" busy={save.isPending} onCancel={onDone} />
      </div>
    </form>
  )
}


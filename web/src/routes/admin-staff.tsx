import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { createStaff, listStaff, patchStaff } from '../shared/api/ops/staff'
import { qk } from '../shared/api/keys'
import { meQuery } from '../shared/api/ops/session'
import type { RoleRow, StaffRow } from '../shared/api/types'
import { ConfirmDialog, Field, FormActions, FormError, Select, TextInput, useEntityForm } from '../shared/ui/form'
import { Button } from '../shared/ui/button'
import { BottomDialog } from '../shared/ui/dialog'

// Staff is the account list, role assignment and deactivation. It is the narrow
// surface: an administrator's job here is who may do what, not how it is done.
export function AdminStaffRoute() {
  const queryClient = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [deactivating, setDeactivating] = useState<StaffRow | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [resetFor, setResetFor] = useState<string | null>(null)
  const [resetPassword, setResetPassword] = useState('')
  const [resetError, setResetError] = useState<string | null>(null)
  const resetInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (resetFor) {
      resetInputRef.current?.focus()
    }
  }, [resetFor])

  const me = useQuery(meQuery)
  const staff = useQuery({
    queryKey: qk.staff(),
    queryFn: () => listStaff(),
  })

  const roles = staff.data?.roles ?? []

  const applyPatch = useMutation({
    mutationFn: ({ id, body }: { id: string; body: Record<string, unknown> }) =>
      patchStaff(id, body),
    onSuccess: () => {
      setNotice(null)
      setDeactivating(null)
      setResetFor(null)
      setResetPassword('')
      setResetError(null)
      void queryClient.invalidateQueries({ queryKey: qk.staff() })
    },
    onError: (err, variables) => {
      // While the deactivate dialog or the in-row reset expansion is open
      // it carries the error itself, where the action happened.
      if ('password' in variables.body) {
        setResetError(problemDetail(err, 'The account could not be updated. Try again.'))
        return
      }
      if (!deactivating) setNotice(problemDetail(err, 'The account could not be updated. Try again.'))
    },
  })

  return (
    <section>
      <div className="flex items-baseline justify-between gap-4">
        <div>
          <h1 className="text-xl">Staff</h1>
          <p className="mt-1 text-sub text-secondary">Accounts and the role each one holds.</p>
        </div>
        <Button size="sm" onClick={() => setCreating(true)}>
          New account
        </Button>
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
          const patchPending = applyPatch.isPending && applyPatch.variables?.id === row.user_id
          return (
            <li key={row.user_id} className="flex flex-wrap items-center gap-3 border-b border-line py-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-base font-medium text-ink">
                  {row.full_name}
                  {isSelf ? <span className="ml-2 text-sub text-secondary">You</span> : null}
                </p>
                <p className="truncate text-sub text-secondary">{row.email}</p>
              </div>

              <label className="sr-only" htmlFor={`role-${row.user_id}`}>
                Role for {row.full_name}
              </label>
              <select
                id={`role-${row.user_id}`}
                value={row.role_id}
                disabled={isSelf || patchPending}
                onChange={(e) => applyPatch.mutate({ id: row.user_id, body: { role_id: Number(e.target.value) } })}
                className="h-11 md:h-8 rounded-md border border-line bg-surface px-2 text-sub text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep disabled:opacity-60"
              >
                {roles.map((role) => (
                  <option key={role.role_id} value={role.role_id}>
                    {role.name}
                  </option>
                ))}
              </select>

              <p className="w-20 shrink-0 text-right text-sub text-secondary">
                {row.is_active ? 'Active' : 'Off'}
              </p>

              <Button
                variant={row.is_active ? 'dangerQuiet' : 'secondary'}
                size="xs"
                className="shrink-0"
                disabled={isSelf}
                pending={!row.is_active && patchPending}
                pendingLabel="Working…"
                onClick={() =>
                  row.is_active
                    ? setDeactivating(row)
                    : applyPatch.mutate({ id: row.user_id, body: { is_active: true } })
                }
              >
                {row.is_active ? 'Deactivate' : 'Activate'}
              </Button>

              <Button
                variant="secondary"
                size="xs"
                className="shrink-0"
                onClick={() => {
                  setResetFor(resetFor === row.user_id ? null : row.user_id)
                  setResetPassword('')
                  setResetError(null)
                }}
              >
                Reset password
              </Button>

              {resetFor === row.user_id ? (
                <form
                  className="flex basis-full flex-wrap items-end gap-2"
                  onSubmit={(e) => {
                    e.preventDefault()
                    setResetError(null)
                    applyPatch.mutate({ id: row.user_id, body: { password: resetPassword } })
                  }}
                >
                  <label className="sr-only" htmlFor={`reset-${row.user_id}`}>
                    New password for {row.full_name}
                  </label>
                  <input
                    ref={resetInputRef}
                    id={`reset-${row.user_id}`}
                    type="password"
                    autoComplete="new-password"
                    value={resetPassword}
                    disabled={patchPending}
                    onChange={(e) => setResetPassword(e.target.value)}
                    placeholder="New password, at least 10 characters"
                    className="h-11 md:h-8 min-w-0 flex-1 rounded-md border border-line bg-surface px-2 text-sub text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
                  />
                  <Button type="submit" size="sm" pending={applyPatch.isPending} pendingLabel="Resetting" disabled={resetPassword.length < 10}>
                    Set password
                  </Button>
                  <Button
                    variant="quiet"
                    size="sm"
                    disabled={patchPending}
                    onClick={() => {
                      setResetFor(null)
                      setResetPassword('')
                      setResetError(null)
                    }}
                  >
                    Cancel
                  </Button>
                  {resetError ? (
                    <p role="alert" className="basis-full text-sub text-red">
                      {resetError}
                    </p>
                  ) : null}
                  <p className="basis-full text-sub text-secondary">
                    Their current sessions end at once. Tell them the new password yourself.
                  </p>
                </form>
              ) : null}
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
          busy={applyPatch.isPending}
          error={applyPatch.isError ? problemDetail(applyPatch.error, 'The account could not be updated. Try again.') : null}
          onConfirm={() => applyPatch.mutate({ id: deactivating.user_id, body: { is_active: false } })}
          onClose={() => setDeactivating(null)}
        />
      ) : null}
    </section>
  )
}

function StaffForm({ roles, onDone }: { roles: RoleRow[]; onDone: () => void }) {
  const queryClient = useQueryClient()
  const formRef = useRef<HTMLFormElement>(null)
  const [email, setEmail] = useState('')
  const [fullName, setFullName] = useState('')
  const [password, setPassword] = useState('')
  const [roleID, setRoleID] = useState(String(roles[0]?.role_id ?? ''))

  const { error, fields, submit, pending } = useEntityForm({
    submit: async () => createStaff({ email, full_name: fullName, password, role_id: Number(roleID) }),
    fallback: 'The account could not be created. Try again.',
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.staff() })
      onDone()
    },
  })

  return (
    <BottomDialog
      open
      onOpenChange={(next) => {
        if (!next && !pending) {
          onDone()
        }
      }}
      title="New account"
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        formRef.current?.querySelector<HTMLElement>('input')?.focus()
      }}
    >
      <form ref={formRef} onSubmit={submit}>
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
          <FormActions
            submitLabel="Create account"
            busy={pending}
            onCancel={() => {
              if (!pending) {
                onDone()
              }
            }}
          />
        </div>
      </form>
    </BottomDialog>
  )
}


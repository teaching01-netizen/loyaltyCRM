import { LocalList, Pagination, pageRows, usePage } from '../shared/ui/pagination'
import { snackbar } from '../shared/snackbar'
import { useFilter } from '../shared/use-filter'
import { queryGate } from '../shared/ui/async'
import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { describeDevice, timeAgo } from '../shared/device-label'
import { createStaff, listStaff, listStaffSessions, patchStaff, revokeAllStaffSessions, revokeStaffSession } from '../shared/api/ops/staff'
import { qk } from '../shared/api/keys'
import { meQuery } from '../shared/api/ops/session'
import type { RoleRow, StaffRow } from '../shared/api/types'
import { ConfirmDialog, SearchField, Field, FormActions, FormError, Select, TextInput, useEntityForm } from '../shared/ui/form'
import { Button } from '../shared/ui/button'
import { BottomDialog, useDiscard } from '../shared/ui/dialog'

// Staff is the account list, role assignment and deactivation. It is the narrow
// surface: an administrator's job here is who may do what, not how it is done.
export function AdminStaffRoute() {
  const queryClient = useQueryClient()
  const [search, setSearch] = useFilter('search')
  const [creating, setCreating] = useState(false)
  const [deactivating, setDeactivating] = useState<StaffRow | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [resetFor, setResetFor] = useState<string | null>(null)
  const [resetPassword, setResetPassword] = useState('')
  const [resetError, setResetError] = useState<string | null>(null)
  const discard = useDiscard('The unsaved temporary password will be lost.')
  function switchReset(next: string | null) {
    discard.request(Boolean(resetPassword), () => {
      setResetFor(next)
      setResetPassword('')
      setResetError(null)
    })
  }
  const resetInputRef = useRef<HTMLInputElement>(null)
  const [sessionsFor, setSessionsFor] = useState<StaffRow | null>(null)
  const [review, setReview] = useState<{title: string; description: string; label: string; commit: () => void}>()
  const [sessionError, setSessionError] = useState<string | null>(null)
  const staffSessions = useQuery({
    queryKey: ['staff-sessions', sessionsFor?.user_id ?? ''],
    queryFn: () => listStaffSessions(sessionsFor!.user_id),
    enabled: sessionsFor != null,
  })
  const sessionAction = useMutation({
    mutationFn: async ({ kind, sessionId }: { kind: 'one' | 'all'; sessionId?: string }) => {
      if (!sessionsFor) return
      if (kind === 'one' && sessionId) await revokeStaffSession(sessionsFor.user_id, sessionId)
      else if (kind === 'all') await revokeAllStaffSessions(sessionsFor.user_id)
    },
    onSuccess: () => {
      setSessionError(null)
      void queryClient.invalidateQueries({ queryKey: ['staff-sessions', sessionsFor?.user_id ?? ''] })
      void queryClient.invalidateQueries({ queryKey: qk.staff() })
    },
    onError: (err) => setSessionError(problemDetail(err, 'That could not be done. Try again.')),
  })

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

  const paging = usePage()
  const term = search.trim().toLowerCase()
  const accounts = staff.data?.staff.filter(row =>
    (row.user_id === resetFor && Boolean(resetPassword)) || [row.full_name, row.email, row.role].some(value => value.toLowerCase().includes(term)),
  )

  const applyPatch = useMutation({
    mutationFn: ({ id, body }: { id: string; body: Record<string, unknown> }) =>
      patchStaff(id, body),
    onSuccess: (_, variables) => {
      snackbar.show('password' in variables.body ? 'Password reset.' : 'Staff account updated.')
      setNotice(null)
      setDeactivating(null)
      if ('password' in variables.body) {
        setResetFor(null)
        setResetPassword('')
        setResetError(null)
      }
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
      {review && <ConfirmDialog open title={review.title} description={review.description} confirmLabel={review.label}
        onClose={() => setReview(undefined)} onConfirm={() => { setReview(undefined); review.commit() }} />}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl">Staff</h1>
          {queryGate(staff, 'staff')}
          <p className="mt-1 text-sub text-secondary">Accounts and the role each one holds.</p>
        </div>
        <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
          New account
        </Button>
      </div>

      {creating ? <StaffForm roles={roles} onDone={() => setCreating(false)} /> : null}

      {notice ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {notice}
        </p>
      ) : null}
      <fieldset disabled={Boolean(resetPassword)} className="mt-6 max-w-search">
        <SearchField label="Search staff" placeholder="Search name, email or role" value={search}
          onQueryChange={setSearch}
        />
      </fieldset>
      {discard.dialog}
      <ul data-staff-dirty={Boolean(resetPassword)} className="mt-5 border-t border-line">
        {accounts && pageRows(accounts, paging.page).map((row) => {
          const isSelf = row.user_id === me.data?.user_id
          const patchPending = applyPatch.isPending && applyPatch.variables?.id === row.user_id
          return (
            <li key={row.user_id} className="flex flex-wrap items-center gap-3 border-b border-line py-3">
              <div className="min-w-0 basis-full lg:flex-1">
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
                onChange={(e) => {
                  const role_id = Number(e.target.value)
                  setReview({title: 'Change role for ' + row.full_name + '?', label: 'Change role',
                    description: `Replace ${row.role} access with ${roles.find(role => role.role_id === role_id)?.name} permissions.`,
                    commit: () => applyPatch.mutate({id:row.user_id, body:{role_id}})})
                }}
                className="h-11 max-w-full md:h-8 rounded-md border border-line bg-surface px-2 text-sub text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep disabled:opacity-60"
              >
                {roles.map((role) => (
                  <option key={role.role_id} value={role.role_id}>
                    {role.name}
                  </option>
                ))}
              </select>

              <p className="shrink-0 text-sub text-secondary lg:w-16 lg:text-center">
                {row.is_active ? 'Active' : 'Inactive'}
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
                disabled={applyPatch.isPending}
                onClick={() => switchReset(resetFor === row.user_id ? null : row.user_id)}
              >
                Reset password
              </Button>

              <Button
                variant="secondary"
                size="xs"
                className="shrink-0"
                onClick={() => { setSessionError(null); setSessionsFor(row) }}
              >
                Sessions
              </Button>

              {resetFor === row.user_id ? (
                <form
                  className="flex basis-full flex-wrap items-end gap-2"
                  onSubmit={(e) => {
                    e.preventDefault()
                    setResetError(null)
                    setReview({title: 'Reset password for ' + row.full_name + '?', label: 'Replace password',
                      description: 'The old password stops working. They must change the temporary password at sign-in.',
                      commit: () => applyPatch.mutate({ id: row.user_id, body: { password: resetPassword } })})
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
                    onClick={() => switchReset(null)}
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

      <Pagination {...paging} total={accounts?.length} disabled={Boolean(resetPassword)} />
      {term && accounts?.length === 0 && <p role="status" className="mt-6">No staff match your search.</p>}
      {!term && staff.data && staff.data.staff.length === 0 ? (
        <p className="mt-8 text-base text-ink">No accounts yet.</p>
      ) : null}

      {sessionsFor ? (
        <BottomDialog
          open
          onOpenChange={(open) => { if (!open && !sessionAction.isPending) setSessionsFor(null) }}
          title={`Sessions for ${sessionsFor.full_name}`}
          description="Ending a session signs that browser out at once."
        >
          {sessionError ? (
            <p role="alert" className="mb-3 text-sub text-red">{sessionError}</p>
          ) : null}
          {staffSessions.isError ? queryGate(staffSessions, "sessions") : staffSessions.isPending ? (
            <p role="status" className="text-sub text-secondary">Loading sessions…</p>
          ) : staffSessions.data && staffSessions.data.sessions.length > 0 ? (
            <LocalList rows={staffSessions.data.sessions} label="Search sessions" placeholder="Device or IP address"
              text={row => `${describeDevice(row.user_agent)} ${row.ip ?? ''}`}>{visible => (
              <ul className="divide-y divide-line">
                {visible.map((session) => (
                  <li key={session.session_id} className="flex items-center gap-3 py-3">
                    <div className="min-w-0 flex-1">
                      <p className="text-base text-ink">{describeDevice(session.user_agent)}{session.this_session ? <span className="text-sub text-secondary"> · this session</span> : null}</p>
                      <p className="mt-0.5 text-sub text-secondary">{session.ip || 'unknown address'} · active {timeAgo(session.last_seen_at)}</p>
                    </div>
                    <Button variant="dangerQuiet" size="xs" className="shrink-0" disabled={sessionAction.isPending} onClick={() => setReview({title: 'Confirm for ' + sessionsFor.full_name + '?', label: 'End session', description: 'Sign out this browser immediately: ' + describeDevice(session.user_agent), commit: () => sessionAction.mutate({ kind: 'one', sessionId: session.session_id })})}>
                      End
                    </Button>
                  </li>
                ))}
              </ul>
            )}</LocalList>
          ) : (
            <p className="text-sub text-secondary">No active sessions.</p>
          )}
          <div className="mt-4 flex flex-wrap gap-2">
            <Button variant="dangerQuiet" size="sm" disabled={sessionAction.isPending} onClick={() => setReview({title: 'Confirm for ' + sessionsFor.full_name + '?', label: 'Sign out everywhere', description: 'Sign out every active browser immediately.', commit: () => sessionAction.mutate({ kind: 'all' })})}>End all sessions</Button>
          </div>
        </BottomDialog>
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
  const [roleID, setRoleID] = useState('')

  const { error, fields, submit, pending } = useEntityForm({
    submit: async () => createStaff({ email, full_name: fullName, password, role_id: Number(roleID) }),
    fallback: 'The account could not be created. Try again.',
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.staff() })
      snackbar.show('Staff account created.')
      onDone()
    },
  })

  return (
    <BottomDialog
      open
      dismissible={!pending}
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

          <Field label="Full name" error={fields.full_name}>
            {(id, invalid) => (
              <TextInput id={id} invalid={invalid} value={fullName} onChange={(e) => setFullName(e.target.value)} />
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
              <Select required id={id} invalid={invalid} value={roleID} onChange={(e) => setRoleID(e.target.value)}>
                <option value="" disabled>Choose a role</option>
                {roles.map(role => <option key={role.role_id} value={role.role_id}>{role.name}</option>)}
              </Select>
            )}
          </Field>
        </div>

        <div className="mt-6 space-y-4">
          <FormError message={error} />
          <FormActions
            submitLabel="Create account"
            busy={pending}
          />
        </div>
      </form>
    </BottomDialog>
  )
}


import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, put, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { RoleList, RoleRow } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'

// Role and permission. The ten flags are the whole model, and this is the only
// screen that changes them.
export function AdminRolesRoute() {
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<RoleRow | null>(null)

  const roles = useQuery({
    queryKey: qk.roles(),
    queryFn: () => api<RoleList>('/roles'),
  })

  return (
    <section>
      <h1 className="text-xl">Roles and permissions</h1>
      <p className="mt-1 text-sub text-muted">
        A role decides which parts of the system its people can reach.
      </p>

      {queryGate(roles, 'roles')}

      {roles.data ? (
        <ul className="mt-6 border-t border-line">
          {roles.data.roles.map((role) => (
            <li key={role.role_id} className="border-b border-line py-3">
              <div className="flex items-center gap-3">
                <div className="min-w-0 flex-1">
                  <p className="text-base font-medium text-ink">{role.name}</p>
                  <p className="num mt-0.5 text-sub text-muted">
                    {role.permissions.length} of {roles.data.all_permissions.length} permissions
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setSelected(role)}
                  className="h-9 rounded-md border border-line px-3 text-sub font-medium text-ink"
                >
                  Edit
                </button>
              </div>
            </li>
          ))}
        </ul>
      ) : null}

      {selected && roles.data ? (
        <PermissionSheet
          role={selected}
          allPermissions={roles.data.all_permissions}
          onClose={() => setSelected(null)}
          onSaved={(role) => {
            queryClient.setQueryData<RoleList>(qk.roles(), (old) => {
              if (!old) {
                return old
              }
              return {
                ...old,
                roles: old.roles.map((row) => (row.role_id === role.role_id ? role : row)),
              }
            })
            setSelected(null)
          }}
        />
      ) : null}
    </section>
  )
}

function PermissionSheet({
  role,
  allPermissions,
  onClose,
  onSaved,
}: {
  role: RoleRow
  allPermissions: string[]
  onClose: () => void
  onSaved: (role: RoleRow) => void
}) {
  const [flags, setFlags] = useState<string[]>(role.permissions)
  const [error, setError] = useState<string | null>(null)

  const save = useMutation({
    mutationFn: () => put<RoleRow>(`/roles/${role.role_id}`, { permissions: flags }),
    onSuccess: onSaved,
    onError: (err) => {
      setError(err instanceof ProblemError ? err.problem.detail : 'The role could not be saved.')
    },
  })

  const toggle = (permission: string) => {
    setFlags((current) =>
      current.includes(permission)
        ? current.filter((p) => p !== permission)
        : [...current, permission],
    )
  }

  return (
    <div className="fixed inset-0 z-30 flex items-end bg-ink/40" role="presentation" onClick={onClose}>
      <div
        role="dialog"
        aria-label={`Permissions for ${role.name}`}
        className="mx-auto w-full max-w-[32rem] rounded-t-xl bg-surface p-6"
        onClick={(event) => event.stopPropagation()}
      >
        <p className="text-md font-semibold text-ink">{role.name}</p>
        <p className="mt-1 text-sub text-muted">
          {flags.length} of {allPermissions.length} selected
        </p>

        <ul className="mt-4 grid grid-cols-2 gap-x-4">
          {allPermissions.map((permission) => (
            <li key={permission}>
              <label className="flex h-10 items-center gap-2.5 text-base text-ink">
                <input
                  type="checkbox"
                  checked={flags.includes(permission)}
                  onChange={() => toggle(permission)}
                  className="h-4 w-4 rounded-sm border border-line accent-[var(--color-tealdeep)]"
                />
                {permissionLabel(permission)}
              </label>
            </li>
          ))}
        </ul>

        {error ? (
          <p role="alert" className="mt-3 text-sub text-red">
            {error}
          </p>
        ) : null}

        <div className="mt-6 flex items-center gap-3">
          <button
            type="button"
            onClick={() => save.mutate()}
            disabled={save.isPending}
            className="h-10 flex-1 rounded-md bg-tealdeep text-base font-medium text-surface disabled:opacity-60"
          >
            {save.isPending ? 'Saving' : 'Save permissions'}
          </button>
          <button type="button" onClick={onClose} className="h-10 rounded-md px-4 text-base text-muted">
            Cancel
          </button>
        </div>
      </div>
    </div>
  )
}

function permissionLabel(permission: string): string {
  switch (permission) {
    case 'home':
      return 'Home'
    case 'class_attendance':
      return 'Class attendance'
    case 'course':
      return 'Courses'
    case 'campaign':
      return 'Campaigns'
    case 'student':
      return 'Student profile'
    case 'reward':
      return 'Rewards'
    case 'redemption':
      return 'Redemption'
    case 'point':
      return 'Points'
    case 'role_permission':
      return 'Roles'
    case 'administrator':
      return 'Administrators'
    default:
      return permission
  }
}

import { LocalList } from '../shared/ui/pagination'
import { snackbar } from '../shared/snackbar'
import { useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { createRole, deleteRole, listRoles, updateRolePermissions } from '../shared/api/ops/staff'
import { qk } from '../shared/api/keys'
import type { RoleList, RoleRow } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { BottomDialog, DialogClose } from '../shared/ui/dialog'
import { ConfirmDialog } from '../shared/ui/form'

// Role and permission. The ten flags are the whole model, and this is the only
// screen that changes them.
export function AdminRolesRoute() {
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<RoleRow | null>(null)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<RoleRow | null>(null)

  const remove = useMutation({
    mutationFn: (id: number) => deleteRole(id),
    onSuccess: (_data, id) => {
      snackbar.show('Role deleted.')
      setDeleting(null)
      queryClient.setQueryData<RoleList>(qk.roles(), (old) =>
        old ? { ...old, roles: old.roles.filter((r) => r.role_id !== id) } : old,
      )
    },
    // No onError close: the ConfirmDialog stays open and carries the error.
  })

  const roles = useQuery({
    queryKey: qk.roles(),
    queryFn: () => listRoles(),
  })

  return (
    <section>
      <h1 className="text-xl">Roles and permissions</h1>
      <p className="mt-1 text-sub text-secondary">
        A role decides which parts of the system its people can reach.
      </p>
      <div className="mt-4">
        <Button variant="primary" size="sm" onClick={() => setCreating(true)}>
          Create role
        </Button>
      </div>
      {queryGate(roles, 'roles')}

      {roles.data ? (
        <LocalList rows={roles.data.roles} label="Search roles" placeholder="Role or permission"
          text={row => `${row.name} ${row.permissions.map(permissionLabel).join(' ')}`}>{visible => (
          <ul className="mt-6 border-t border-line">
            {visible.map((role) => (
              <li key={role.role_id} className="border-b border-line py-3">
                <div className="flex items-center gap-3">
                  <div className="min-w-0 flex-1">
                    <p className="text-base font-medium text-ink">{role.name}</p>
                    <p className="num mt-0.5 text-sub text-secondary">
                      {role.permissions.length} of {roles.data!.all_permissions.length} permissions
                    </p>
                  </div>
                  <Button variant="secondary" size="xs" onClick={() => setSelected(role)}>
                    Edit
                  </Button>
                  <Button variant="dangerQuiet" size="xs" onClick={() => setDeleting(role)}>
                    Delete
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}</LocalList>
      ) : null}

      {creating && roles.data ? (
        <CreateRoleSheet
          allPermissions={roles.data.all_permissions}
          onClose={() => setCreating(false)}
          onSaved={(role) => {
            queryClient.setQueryData<RoleList>(qk.roles(), (old) =>
              old ? { ...old, roles: [...old.roles, role] } : old,
            )
            snackbar.show('Role created.')
            setCreating(false)
          }}
        />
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
            snackbar.show('Permissions saved.')
            setSelected(null)
          }}
        />
      ) : null}

      {deleting ? (
        <ConfirmDialog
          open
          title={`Delete ${deleting.name}?`}
          description="The role is removed. If any account still carries this role, the server refuses the delete until those accounts are reassigned — and it refuses to delete the last administrator role."
          confirmLabel="Delete role"
          busy={remove.isPending}
          error={remove.isError ? problemDetail(remove.error, 'That role could not be deleted.') : null}
          onConfirm={() => remove.mutate(deleting.role_id)}
          onClose={() => setDeleting(null)}
        />
      ) : null}
    </section>
  )
}

// PermissionChecklist is the one permission picker both role sheets use:
// same flags state shape, same toggle rule, same labels.
function PermissionChecklist({
  allPermissions,
  flags,
  onToggle,
}: {
  allPermissions: string[]
  flags: string[]
  onToggle: (permission: string) => void
}) {
  return (
    <ul className="mt-4 grid grid-cols-2 gap-x-4">
      {allPermissions.map((permission) => (
        <li key={permission}>
          <label className="flex min-h-11 items-center gap-2.5 text-base text-ink">
            <input
              type="checkbox"
              checked={flags.includes(permission)}
              onChange={() => onToggle(permission)}
              className="h-4 w-4 shrink-0 rounded-sm border border-line accent-tealdeep"
            />
            {permissionLabel(permission)}
          </label>
        </li>
      ))}
    </ul>
  )
}

function toggleFlag(current: string[], permission: string): string[] {
  return current.includes(permission)
    ? current.filter((p) => p !== permission)
    : [...current, permission]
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

  const [review, setReview] = useState(false)
  const save = useMutation({
    mutationFn: () => updateRolePermissions(role.role_id, flags),
    onSuccess: onSaved,
    onError: (err) => {
      setError(problemDetail(err, 'The role could not be saved.'))
    },
  })

  const toggle = (permission: string) => setFlags((current) => toggleFlag(current, permission))

  return (
    <BottomDialog
      open
      dismissible={!save.isPending}
      onOpenChange={(next) => {
        if (!next && !save.isPending) onClose()
      }}
      title={role.name}
      description={`${flags.length} of ${allPermissions.length} selected`}
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        ;(event.currentTarget as HTMLElement).querySelector<HTMLElement>('input')?.focus()
      }}
    >

        <ConfirmDialog open={review} title={`Change access for everyone with the ${role.name} role?`}
          description={`Add: ${flags.filter(p => !role.permissions.some(old => old === p)).map(permissionLabel).join(', ') || 'none'}. Remove: ${role.permissions.filter(p => !flags.includes(p)).map(permissionLabel).join(', ') || 'none'}.`}
          confirmLabel="Apply permissions" onClose={() => setReview(false)} onConfirm={() => { setReview(false); save.mutate() }} />
        <PermissionChecklist allPermissions={allPermissions} flags={flags} onToggle={toggle} />

        {error ? (
          <p role="alert" className="mt-3 text-sub text-red">
            {error}
          </p>
        ) : null}

      <div className="mt-6 flex items-center gap-3">
        <Button className="flex-1" pending={save.isPending} pendingLabel="Saving" onClick={() => setReview(true)}>
          Save permissions
        </Button>
        <DialogClose asChild><Button variant="quiet" disabled={save.isPending}>Cancel</Button></DialogClose>
      </div>
    </BottomDialog>
  )
}

function CreateRoleSheet({
  allPermissions,
  onClose,
  onSaved,
}: {
  allPermissions: string[]
  onClose: () => void
  onSaved: (role: RoleRow) => void
}) {
  const [name, setName] = useState('')
  const [flags, setFlags] = useState<string[]>([])
  const [error, setError] = useState<string | null>(null)
  const nameRef = useRef<HTMLInputElement>(null)

  const create = useMutation({
    mutationFn: () => createRole(name.trim(), flags),
    onSuccess: onSaved,
    onError: (err) => {
      setError(problemDetail(err, 'The role could not be created.'))
    },
  })

  const toggle = (permission: string) => setFlags((current) => toggleFlag(current, permission))

  return (
    <BottomDialog
      open
      dismissible={!create.isPending}
      onOpenChange={(next) => {
        if (!next && !create.isPending) onClose()
      }}
      title="New role"
      description="Name it for the job it does, then tick what its people may reach."
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        nameRef.current?.focus()
      }}
    >
      <label className="mt-4 block">
        <span className="text-sub font-medium text-ink">Role name</span>
        <input
          ref={nameRef}
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Front desk"
          className="mt-1.5 h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
        />
      </label>

      <PermissionChecklist allPermissions={allPermissions} flags={flags} onToggle={toggle} />

      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}

      <div className="mt-6 flex items-center gap-3">
        <Button
          className="flex-1"
          pending={create.isPending}
          pendingLabel="Creating"
          disabled={name.trim().length < 2}
          onClick={() => create.mutate()}
        >
          Create role
        </Button>
        <DialogClose asChild><Button variant="quiet" disabled={create.isPending}>Cancel</Button></DialogClose>
      </div>
    </BottomDialog>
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

import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import { formatAge } from '../shared/format'
import type { AuditEntry } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'

// The audit log is read only. It answers "who did this", which is the one
// question a coordinator asks months after a points mistake.
export function AdminAuditRoute() {
  const [entity, setEntity] = useState('')
  const [action, setAction] = useState('')
  const [query, setQuery] = useState('')

  const log = useQuery({
    queryKey: qk.audit({ entity, action, entity_id: query }),
    queryFn: () =>
      api<{ entries: AuditEntry[] }>(
        `/audit?entity=${encodeURIComponent(entity)}&action=${encodeURIComponent(action)}&entity_id=${encodeURIComponent(query)}`,
      ),
  })

  const actions = useQuery({
    queryKey: ['audit', 'actions'],
    queryFn: () => api<{ actions: string[] }>('/audit/actions'),
    staleTime: 5 * 60_000,
  })

  return (
    <section>
      <h1 className="text-xl">Audit log</h1>
      <p className="mt-1 text-sub text-muted">Every change, and who made it.</p>

      <div className="mt-6 flex flex-wrap gap-2">
        <input
          type="search"
          placeholder="Student or entity id"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-10 w-full max-w-[20rem] rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        />
        <select
          value={action}
          onChange={(event) => setAction(event.target.value)}
          className="h-10 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        >
          <option value="">Every action</option>
          {actions.data?.actions.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
        <select
          value={entity}
          onChange={(event) => setEntity(event.target.value)}
          className="h-10 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        >
          <option value="">Every entity</option>
          <option value="student">Student</option>
          <option value="course">Course</option>
          <option value="campaign">Campaign</option>
          <option value="reward">Reward</option>
          <option value="redemption">Redemption</option>
          <option value="user">Staff account</option>
          <option value="role">Role</option>
          <option value="points_ledger">Ledger</option>
        </select>
      </div>

      <div className="mt-6 border-t border-line">
        {queryGate(log, 'the log')}

        {log.data && log.data.entries.length === 0 ? (
          <div className="py-8">
            <p className="text-base text-ink">Nothing recorded yet.</p>
            <p className="mt-1 text-sub text-muted">
              An award, a correction, a check-in or a role change appears here.
            </p>
          </div>
        ) : null}

        <ul>
          {log.data?.entries.map((entry) => (
            <li key={entry.entry_id} className="border-b border-line py-3">
              <div className="flex flex-wrap items-baseline gap-x-2">
                <p className="text-base font-medium text-ink">{label(entry.action)}</p>
                <p className="text-sub text-muted">{entry.actor_name || 'The system'}</p>
                <div className="flex-1" />
                <p className="num text-sub text-muted">{relative(entry.at)}</p>
              </div>
              <p className="mt-0.5 text-sub text-muted">
                {entityLabel(entry.entity)} · <span className="num">{entry.entity_id}</span>
              </p>
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}

function label(action: string): string {
  const words = action.split('.')
  const verb = words[1] ?? ''
  const noun = words[0] ?? ''
  return `${capitalise(verb)} ${noun}`
}

function capitalise(value: string): string {
  return value ? value[0]!.toUpperCase() + value.slice(1) : value
}

function entityLabel(entity: string): string {
  switch (entity) {
    case 'student':
      return 'Student'
    case 'course':
      return 'Course'
    case 'campaign':
      return 'Campaign'
    case 'reward':
      return 'Reward'
    case 'redemption':
      return 'Redemption'
    case 'user':
      return 'Staff account'
    case 'role':
      return 'Role'
    case 'points_ledger':
      return 'Ledger entry'
    default:
      return entity
  }
}

function relative(at: string): string {
  const hours = (Date.now() - new Date(at).getTime()) / 3_600_000
  return Number.isNaN(hours) ? '' : formatAge(Math.max(0, hours))
}

import { useFilter, useCursorPages } from '../shared/use-filter'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useDebouncedValue } from '../shared/use-debounced'

import { listAudit, listAuditActions } from '../shared/api/ops/audit'
import { qk } from '../shared/api/keys'
import { formatAge, formatDateTime } from '../shared/format'

import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'

// The audit log is read only. It answers "who did this", which is the one
// question a coordinator asks months after a points mistake.
export function AdminAuditRoute() {
  const [entity, setEntity] = useFilter('entity')
  const [action, setAction] = useFilter('action')
  const [query, setQuery] = useFilter('query')
  // S18: older-page cursor stack. Each entry is the last entry id of the
  // page above; switching filters resets the stack to the first page.
  const { after, older, newer } = useCursorPages('auditPages')

  const debouncedQuery = useDebouncedValue(query)
  // S18: fetch one past the page (51) so "has older" is exact. A page of
  // exactly 50 fetched rows is the last page — no empty-page click-through.
  // The 51st row is a probe only: it is never displayed, and the Older
  // cursor is the last displayed entry, so the probe row leads the next page.
  const log = useQuery({
    queryKey: qk.audit({ entity, action, entity_id: debouncedQuery, ...(after !== undefined ? { after: String(after) } : {}) }),
    queryFn: () => listAudit(entity, action, debouncedQuery, after, 51),
    placeholderData: keepPreviousData,
  })
  const fetched = log.data?.entries ?? []
  const entries = fetched.slice(0, 50)
  const hasOlder = fetched.length > 50

  const actions = useQuery({
    queryKey: qk.auditActions(),
    queryFn: () => listAuditActions(),
    staleTime: 5 * 60_000,
  })

  return (
    <section>
      <h1 className="text-xl">Audit log</h1>
      <p className="mt-1 text-sub text-secondary">Every change, and who made it.</p>

      <div className="mt-6 flex flex-wrap gap-2">
        <input
          type="search"
          aria-label="Search by W-code or record number"
          placeholder="W-code or record number"
          value={query}
          onChange={(event) => { setQuery(event.target.value, ['auditPages']) }}
          className="h-11 md:h-10 w-full max-w-search-sm rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
        />
        <select
          aria-label="Action"
          value={action}
          onChange={(event) => { setAction(event.target.value, ['auditPages']) }}
          className="h-11 md:h-10 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
        >
          <option value="">Every action</option>
          {actions.data?.actions.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
        <select
          aria-label="Record type"
          value={entity}
          onChange={(event) => { setEntity(event.target.value, ['auditPages']) }}
          className="h-11 md:h-10 rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
        >
          <option value="">Every entity</option>
          <option value="student">Student</option>
          <option value="course">Course</option>
          <option value="campaign">Campaign</option>
          <option value="enrollment">Enrollment</option>
          <option value="reward">Reward</option>
          <option value="redemption">Redemption</option>
          <option value="user">Staff account</option>
          <option value="role">Role</option>
          <option value="points_ledger">Ledger</option>
        </select>
      </div>

      <div className="mt-6 border-t border-line">
        {actions.isError && queryGate(actions, 'audit actions')}
        {queryGate(log, 'the log')}

        {log.data && fetched.length === 0 ? (
          <div className="py-8">
            <p className="text-base text-ink">Nothing recorded yet.</p>
            <p className="mt-1 text-sub text-secondary">
              An award, a correction, a check-in or a role change appears here.
            </p>
          </div>
        ) : null}

        <ul>
          {entries.map((entry) => (
            <li key={entry.entry_id} className="border-b border-line py-3">
              <div className="flex flex-wrap items-baseline gap-x-2">
                <p className="text-base font-medium text-ink">{label(entry.action)}</p>
                <p className="text-sub text-secondary">{entry.actor_name || 'The system'}</p>
                <div className="flex-1" />
                <p className="num text-sub text-secondary">{formatDateTime(entry.at)} · {relative(entry.at)}</p>
              </div>
              <p className="mt-0.5 text-sub text-secondary">
                {entityLabel(entry.entity)} · <span className="whitespace-nowrap font-mono">{entry.wcode ?? (/[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}/i.test(entry.entity_id) ? 'Record ' + entry.entry_id : entry.entity_id)}</span>
              </p>
            </li>
          ))}
        </ul>

        {after !== undefined || hasOlder ? (
          <div className="flex items-center gap-3 py-4">
            {after !== undefined ? (
              <Button
                variant="secondary"
                size="sm"
                pending={log.isFetching || query !== debouncedQuery}
                pendingLabel="Loading"
                onClick={newer}
              >
                Newer entries
              </Button>
            ) : null}
            {hasOlder ? (
              <Button
                variant="secondary"
                size="sm"
                pending={log.isFetching || query !== debouncedQuery}
                pendingLabel="Loading"
                onClick={() => {
                  const last = entries[entries.length - 1]
                  if (last) {
                    older(last.entry_id)
                  }
                }}
              >
                Older entries
              </Button>
            ) : null}
          </div>
        ) : null}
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
    case 'enrollment':
      return 'Enrollment'
    default:
      return entity
  }
}

function relative(at: string): string {
  const hours = (Date.now() - new Date(at).getTime()) / 3_600_000
  return Number.isNaN(hours) ? '' : formatAge(Math.max(0, hours))
}

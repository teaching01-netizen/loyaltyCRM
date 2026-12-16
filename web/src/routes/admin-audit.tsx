import { Pagination, usePage, pageSize } from '../shared/ui/pagination'
import { useFilter } from '../shared/use-filter'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { SearchField } from '../shared/ui/form'

import { listAudit, listAuditActions } from '../shared/api/ops/audit'
import { qk } from '../shared/api/keys'
import { formatAge, formatDateTime } from '../shared/format'

import { queryGate } from '../shared/ui/async'

// The audit log is read only. It answers "who did this", which is the one
// question a coordinator asks months after a points mistake.
export function AdminAuditRoute() {
  const [entity, setEntity] = useFilter('entity')
  const [action, setAction] = useFilter('action')
  const [query, setQuery] = useFilter('query')
  const paging = usePage('auditPages')
  const log = useQuery({
    queryKey: qk.audit({ entity, action, entity_id: query, page: String(paging.page) }),
    queryFn: () => listAudit(entity, action, query, paging.page, pageSize),
    placeholderData: keepPreviousData,
  })
  const entries = log.data?.entries ?? []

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
        <SearchField label="Search by W-code or record number" placeholder="W-code, record number or staff name"
          value={query} onQueryChange={value => setQuery(value, ['auditPages'])} />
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

        {log.data && entries.length === 0 && (query || entity || action) ? (
          <p className="py-8" role="status">No entries match these filters.</p>
        ) : log.data && entries.length === 0 ? (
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

        {log.data && <Pagination {...paging} total={log.data.total ?? log.data.entries.length} disabled={log.isPlaceholderData} />}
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

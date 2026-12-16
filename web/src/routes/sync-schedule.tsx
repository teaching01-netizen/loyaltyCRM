import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, problemDetail } from '../shared/api/client'
import { Button } from '../shared/ui/button'
import { qk } from '../shared/api/keys'

type Settings = { mode: string; minutes: number; revision: number }
type Schedule = Settings & {
  next_run: string | null
  last_applied: string | null
  last_job: number | null
  last_error: string
  running: number | null
}

const date = (value: string | null) => value ? new Date(value).toLocaleString() : '—'
const route = '/migration/schedule'

export function SyncSchedule({ configured, onView, busy }: {
  configured: boolean
  onView: (id: number) => void
  busy: boolean
}) {
  const client = useQueryClient()
  const schedule = useQuery({ queryKey: [route], queryFn: () => api<Schedule>(route), refetchInterval: 15000, retry: false })
  const [draft, setDraft] = useState<Settings>()
  const [feedback, setFeedback] = useState('')
  const action = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: Settings; message: string }) => post(path, body),
    onMutate: () => setFeedback(''),
    onSuccess: async (_, input) => {
      await schedule.refetch()
      if (input.body) setDraft(undefined)
      setFeedback(input.message)
      void client.invalidateQueries({ queryKey: qk.migrationJobs() })
    },
    onError: err => setFeedback(problemDetail(err, 'Could not complete this action.')),
  })
  const current = schedule.data
  if (!current) return schedule.isError ? <p role="alert">Automatic sync settings unavailable.</p> : null
  const { minutes, mode, revision } = draft ?? current
  const job = current.running ?? current.last_job
  return (
    <div className="mt-8 border-t border-line pt-6">
      <h2 className="text-base font-medium text-ink">Automatic sync</h2>
      <p className="mt-1 text-sub text-secondary">Runs on the server even when you close this page. Changes flow from the old Warwick site to this site.</p>
      <form className="mt-4 flex flex-wrap items-end gap-3" onSubmit={event => {
        event.preventDefault()
        action.mutate({ path: route, body: { mode, minutes, revision }, message: mode === 'off' ? 'Schedule turned off.' : 'Schedule saved.' })
      }}>
        <label className="grid gap-1 text-sub">Sync mode
          <select className="rounded-lg border border-line bg-transparent p-2" value={mode}
            onChange={e => setDraft({ minutes, revision, mode: e.target.value })}>
            <option value="off">Off</option>
            <option value="preview">Preview changes only</option>
            <option value="safe">Automatically apply safe changes</option>
            <option value="reconcile">Refresh all details and preview</option>
          </select>
        </label>
        <label className="grid gap-1 text-sub">Interval in minutes
          <input className="w-36 rounded-lg border border-line bg-transparent p-2" type="number" required min={5} max={10080} value={minutes || ''}
            onChange={e => setDraft({ mode, revision, minutes: Number(e.target.value) })} />
        </label>
        <Button size="sm" type="submit" disabled={!draft || action.isPending || (!configured && mode !== 'off')}>Save schedule</Button>
        <Button size="sm" type="button" variant="secondary" disabled={!configured || action.isPending}
          onClick={() => action.mutate({ path: '/migration/connection', message: 'Legacy sign-in verified.' })}>Test connection</Button>
      </form>
      {mode === 'safe' && <p className="mt-2 text-sub">Automatically merges eligible records. Local edits, points, rewards, redemptions and staff accounts stay unchanged.</p>}
      <div className="mt-3 flex flex-wrap items-center gap-3 text-sub text-secondary">
        <span>{current.mode === 'off' ? 'Schedule off' : 'Next run ' + date(current.next_run)}</span>
        <span>Last applied {date(current.last_applied)}</span>
        {job && <Button size="xs" variant="secondary" disabled={busy} onClick={() => onView(job)}>View {current.running ? 'running' : 'scheduled'} job {job}</Button>}
      </div>
      {current.last_error && <p role="alert">{current.last_error}</p>}
      <p role="status">{action.isPending ? 'Working…' : feedback}</p>
    </div>
  )
}

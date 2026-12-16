import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post, problemDetail } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import { Button } from '../shared/ui/button'

type CourseMatch = { id: string; live: string; rebuilt: string; live_dates: string; rebuilt_dates: string }
type Review = { course_matches?: CourseMatch[]; job_id: number; digest: string; additions: Record<string, number>; applied: boolean }
const labels: Record<string, string> = {
  users: 'Staff accounts', points_ledger: 'Points history', point_balances: 'Point balances',
  media_assets: 'Media files', course_campaigns: 'Course campaigns', attendance_sessions: 'Sessions',
  checkins: 'Check-ins',
}

export function FullMerge({ id, disabled }: { id: number; disabled: boolean }) {
  const client = useQueryClient()
  const [confirmed, setConfirmed] = useState(false)
  const [matches, setMatches] = useState<string[]>([])
  const action = useMutation({
    mutationFn: (digest?: string) => post<Review>(`/migration/full-sync/${id}/${digest ? 'apply' : 'review'}`, digest ? { digest, matched_courses: matches } : undefined),
    onSuccess: result => {
      if (result.applied) {
        void client.invalidateQueries({ queryKey: qk.migrationJobs() })
        void client.invalidateQueries({ queryKey: qk.migrationSync(id) })
      }
    },
    onSettled: () => { setConfirmed(false); setMatches([]) },
    retry: false,
  })
  const review = action.data
  const courses = review?.course_matches ?? []
  const ready = courses.every(course => matches.includes(course.id))
  return (
    <div className="mt-5 rounded-xl border border-line p-4">
      <h3 className="font-medium">Full import · Rebuild {id}</h3>
      <p className="mt-1 text-sub text-secondary">Add missing records from the rebuilt database, including staff, media, rewards, redemptions and points. Existing records and staff access are preserved.</p>
      {action.error && <p className="my-2 text-sub text-red" role="alert">{problemDetail(action.error, 'Could not verify the import. Review again before retrying.')}</p>}
      {review ? <>
        <p className="mt-3 font-medium" role="status">{review.applied ? 'Full import applied' : 'Records to import'}</p>
        <dl className="my-3 grid gap-x-6 gap-y-1 text-sub sm:grid-cols-2">
          {Object.entries(review.additions).map(([key, count]) => (
            <div key={key} className="flex justify-between border-b border-line py-1">
              <dt>{labels[key] ?? key.charAt(0).toUpperCase() + key.slice(1)}</dt><dd className="num">{count.toLocaleString()}</dd>
            </div>
          ))}
        </dl>
        {!review.applied && <>
          {courses.length > 0 && <fieldset className="my-4">
            <legend className="font-medium">Confirm course matches ({matches.length}/{courses.length})</legend>
            <p className="mt-1 text-sub">These IDs have different names. Confirm only if both entries are the same course. The live name stays in place and imported records will link to it. If any pair is different, cancel the import.</p>
            <div className="mt-2 max-h-96 overflow-auto">
              {courses.map(course => (
                <div key={course.id} className="border-b border-line py-3 text-sub">
                  <div className="grid gap-2 sm:grid-cols-2">
                    <div><span className="text-secondary">Live site · {course.live_dates}</span><p>{course.live}</p></div>
                    <div><span className="text-secondary">Rebuild · {course.rebuilt_dates}</span><p>{course.rebuilt}</p></div>
                  </div>
                  <label className="mt-2 flex items-center gap-2">
                    <input type="checkbox" checked={matches.includes(course.id)} onChange={e => {
                      const checked = e.target.checked
                      setConfirmed(false)
                      setMatches(prev => courses.filter(c => c.id === course.id ? checked : prev.includes(c.id)).map(c => c.id))
                    }} />
                    ID {course.id} is the same course on both sites
                  </label>
                </div>
              ))}
            </div>
          </fieldset>}
          <p className="text-sub">New staff accounts start disabled. Reset their passwords and review roles before activation. Points use the rebuilt ledger. Quarantined records are excluded.</p>
          <label className="my-3 flex items-start gap-2 text-sub">
            <input type="checkbox" disabled={!ready} checked={confirmed} onChange={e => setConfirmed(e.target.checked)} />
            I reviewed the snapshot date, balance differences and skipped records. Import these records into the live site.
          </label>
          <div className="flex gap-2">
            <Button size="sm" disabled={disabled || !confirmed || !ready} onClick={() => action.mutate(review.digest)}>Apply everything</Button>
            <Button size="sm" variant="secondary" onClick={() => { setConfirmed(false); setMatches([]); action.reset() }}>Cancel</Button>
          </div>
        </>}
      </> : <div className="mt-3">
        <Button size="sm" disabled={disabled} pending={action.isPending} pendingLabel={action.variables ? 'Applying everything…' : 'Checking rebuild…'} onClick={() => action.mutate(undefined)}>Review full import</Button>
      </div>}
    </div>
  )
}

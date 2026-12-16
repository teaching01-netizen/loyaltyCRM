import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { api, del, problemDetail } from '../shared/api/client'
import {
  expireStudentSession,
  isStudent401,
  onStudentGenerationChange,
  qk,
  studentSessionGeneration,
  trackedStudentFetch,
} from '../shared/api/keys'
import { describeDevice, timeAgo } from '../shared/device-label'
import { snackbar } from '../shared/snackbar'
import { resumeStudent } from '../shared/student-intent'
import type { StudentDevice } from '../shared/api/types'
import { Button } from '../shared/ui/button'

// Your devices (SEC-002): every remembered sign-in on every phone/browser,
// newest activity first. Ending one signs that device out at once; the
// device in hand is ended by signing out instead. At most five devices stay
// signed in — a new sign-in replaces the least recently used one.
//
// Like every signed-in student read, the list is keyed by the session
// generation (so a new login never reads the previous student's devices from
// cache) and a 401 takes the one expiry path back to student login.
export function StudentDevicesRoute() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const [generation, setGeneration] = useState(studentSessionGeneration)
  const [expiredHere, setExpiredHere] = useState(false)
  useEffect(() => onStudentGenerationChange((reason) => {
    setGeneration(studentSessionGeneration())
    if (reason === 'begin') setExpiredHere(false)
  }), [])
  const [error, setError] = useState<string | null>(null)
  const queryKey = qk.studentDevices(generation)
  const devices = useQuery({
    queryKey,
    queryFn: () => trackedStudentFetch(queryKey, () => api<{ devices: StudentDevice[] }>('/student/devices')),
    enabled: !expiredHere,
  })
  const revoke = useMutation({
    mutationFn: (sessionId: string) => del(`/student/devices/${encodeURIComponent(sessionId)}`),
    onMutate: () => setError(null),
    onSuccess: () => {
      snackbar.show('Device signed out.')
      void queryClient.invalidateQueries({ queryKey })
    },
    onError: (err) => {
      if (isStudent401(err) && expireStudentSession(queryClient, generation)) {
        setExpiredHere(true)
        navigate(resumeStudent(location), { replace: true, state: { studentExpired: true } })
        return
      }
      setError(problemDetail(err, 'That device could not be signed out. Try again.'))
    },
  })
  const listError = devices.error
  useEffect(() => {
    if (isStudent401(listError) && expireStudentSession(queryClient, generation)) {
      setExpiredHere(true)
      navigate(resumeStudent(location), { replace: true, state: { studentExpired: true } })
    }
  }, [listError, generation, queryClient, navigate, location])
  return (
    <div>
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold text-ink">Your devices</h1>
        <Link className="text-sub text-tealdeep underline" to="/student/bag">Back to bag</Link>
      </header>
      <p className="mt-2 text-sub text-secondary">
        Devices signed in with your student number. End one to sign it out straight away.
      </p>
      {error ? (
        <p role="alert" className="mt-4 text-sub text-red">{error}</p>
      ) : null}
      {devices.isPending ? (
        <p role="status" className="mt-6 text-sub text-secondary">Loading devices…</p>
      ) : devices.isError ? (
        <p role="alert" className="mt-6 text-sub text-red">{problemDetail(devices.error, 'Your devices could not load.')}</p>
      ) : (
        <ul className="mt-6 divide-y divide-line">
          {(devices.data?.devices ?? []).map((device) => (
            <li key={device.session_id} className="flex items-center gap-3 py-3">
              <div className="min-w-0 flex-1">
                <p className="text-base text-ink">
                  {describeDevice(device.user_agent)}
                  {device.this_session ? <span className="text-sub text-secondary"> · this device</span> : null}
                </p>
                <p className="mt-0.5 text-sub text-secondary">
                  Last active {timeAgo(device.last_seen_at)}
                </p>
              </div>
              {device.this_session ? null : (
                <Button
                  variant="dangerQuiet"
                  size="xs"
                  className="shrink-0"
                  disabled={revoke.isPending}
                  pending={revoke.isPending && revoke.variables === device.session_id}
                  pendingLabel="Ending…"
                  onClick={() => revoke.mutate(device.session_id)}
                >
                  End
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

import { snackbar } from '../shared/snackbar'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { describeDevice, timeAgo } from '../shared/device-label'
import { Link } from 'react-router-dom'
import { listMySessions, revokeMySession } from '../shared/api/ops/account'
import { qk } from '../shared/api/keys'
import type { MySession } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { ConfirmDialog } from '../shared/ui/dialog'

// Your own sessions. A person signed in on a classroom desktop and a laptop needs
// to end the one they no longer have, without signing out of the one they hold.
export function AccountRoute() {
  const queryClient = useQueryClient()
  const [ending, setEnding] = useState<MySession | null>(null)

  const sessions = useQuery({
    queryKey: qk.mySessions(),
    queryFn: () => listMySessions(),
  })

  const revoke = useMutation({
    mutationFn: (id: string) => revokeMySession(id),
    onSuccess: () => {
      snackbar.show('Session ended.')
      setEnding(null)
      void queryClient.invalidateQueries({ queryKey: qk.mySessions() })
    },
  })

  const error = revoke.isError ? problemDetail(revoke.error, 'That session could not be ended. Try again.') : null

  return (
    <section className="max-w-account">
      <h1 className="text-xl">Account</h1>
      <p className="mt-1 text-sub text-secondary">
        End a session you no longer use. This one cannot be ended here.
      </p>

      <p className="mt-3 text-sub text-secondary">
        <Link className="text-tealdeep underline" to="/account/password">Change password</Link>
      </p>

      {queryGate(sessions, 'your sessions')}

      {ending && <ConfirmDialog
        open
        title={`End ${describeDevice(ending.user_agent)}?`}
        description={`${ending.ip || 'Unknown address'} · active ${timeAgo(ending.last_seen_at)}. That browser will need to sign in again. This browser stays signed in.`}
        confirmLabel="End that session"
        error={error}
        busy={revoke.isPending}
        onConfirm={() => revoke.mutate(ending.session_id)}
        onClose={() => { revoke.reset(); setEnding(null) }}
      />}

      {sessions.data ? (
        <ul className="mt-6 border-t border-line">
          {sessions.data.sessions.map((session) => (
            <li key={session.session_id} className="border-b border-line py-3">
              <div className="flex items-center gap-3">
                <div className="min-w-0 flex-1">
                  <p className="text-base text-ink">
                    {describeDevice(session.user_agent)}
                    {session.this_session ? <span className="text-secondary"> · </span> : null}
                    {session.this_session ? (
                      <span className="text-sub text-secondary">this session</span>
                    ) : null}
                  </p>
                  <p className="num mt-0.5 text-sub text-secondary">
                    {session.ip || 'unknown address'} · active {timeAgo(session.last_seen_at)}
                  </p>
                </div>

                {session.this_session ? null : (
                  <Button
                    variant="dangerQuiet"
                    size="xs"
                    className="shrink-0"
                    disabled={revoke.isPending}
                    onClick={() => setEnding(session)}
                  >
                    End
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

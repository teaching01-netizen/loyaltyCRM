import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import * as Dialog from '@radix-ui/react-dialog'
import { problemDetail } from '../shared/api/client'
import { listMySessions, revokeMySession } from '../shared/api/ops/account'
import { qk } from '../shared/api/keys'
import type { MySession } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { BottomDialog } from '../shared/ui/dialog'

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
      setEnding(null)
      void queryClient.invalidateQueries({ queryKey: qk.mySessions() })
    },
  })

  const error = revoke.isError ? problemDetail(revoke.error, 'That session could not be ended. Try again.') : null

  return (
    <section className="max-w-account">
      <h1 className="text-xl">Where you are signed in</h1>
      <p className="mt-1 text-sub text-secondary">
        End a session you no longer use. This one cannot be ended here.
      </p>

      {queryGate(sessions, 'your sessions')}

      {error ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {error}
        </p>
      ) : null}

      <ConfirmEnd
        session={ending}
        busy={revoke.isPending}
        onConfirm={(id) => revoke.mutate(id)}
        onClose={() => setEnding(null)}
      />

      {sessions.data ? (
        <ul className="mt-6 border-t border-line">
          {sessions.data.sessions.map((session) => (
            <li key={session.session_id} className="border-b border-line py-3">
              <div className="flex items-center gap-3">
                <div className="min-w-0 flex-1">
                  <p className="text-base text-ink">
                    {browser(session.user_agent)}
                    {session.this_session ? <span className="text-secondary"> · </span> : null}
                    {session.this_session ? (
                      <span className="text-sub text-secondary">this session</span>
                    ) : null}
                  </p>
                  <p className="num mt-0.5 text-sub text-secondary">
                    {session.ip || 'unknown address'} · active {relative(session.last_seen_at)}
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

// browser names the client from the user agent, because "Mozilla/5.0 (Macintosh;
// Intel Mac OS X 10_15_7)" is not a thing a person recognises.
function browser(userAgent: string): string {
  const ua = userAgent.toLowerCase()
  const platform = ua.includes('iphone')
    ? 'iPhone'
    : ua.includes('ipad')
      ? 'iPad'
      : ua.includes('mac os')
        ? 'Mac'
        : ua.includes('windows')
          ? 'Windows'
          : ua.includes('android')
            ? 'Android'
            : 'Browser'
  const client = ua.includes('edg/')
    ? 'Edge'
    : ua.includes('chrome')
      ? 'Chrome'
      : ua.includes('safari')
        ? 'Safari'
        : ua.includes('firefox')
          ? 'Firefox'
          : ''
  return client ? `${client} on ${platform}` : platform
}

function relative(at: string): string {
  const minutes = Math.max(0, (Date.now() - new Date(at).getTime()) / 60_000)
  if (Number.isNaN(minutes)) {
    return 'recently'
  }
  if (minutes < 2) {
    return 'just now'
  }
  if (minutes < 90) {
    return `${Math.round(minutes)} minutes ago`
  }
  const hours = Math.round(minutes / 60)
  if (hours < 36) {
    return `${hours} hours ago`
  }
  return `${Math.round(hours / 24)} days ago`
}


// ConfirmEnd names the session before ending it. Ending the wrong one signs a
// person out of the browser they are standing in front of.
function ConfirmEnd({
  session,
  busy,
  onConfirm,
  onClose,
}: {
  session: MySession | null
  busy: boolean
  onConfirm: (id: string) => void
  onClose: () => void
}) {
  if (!session) {
    return null
  }

  return (
    <BottomDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={`End ${browser(session.user_agent)}?`}
      description="That browser is signed out and has to sign in again. This browser stays signed in."
      width="confirm"
    >

          <div className="mt-6 flex items-center gap-3">
            <Button
              variant="danger"
              className="flex-1"
              pending={busy}
              pendingLabel="Ending"
              onClick={() => onConfirm(session.session_id)}
            >
              End that session
            </Button>
            <Dialog.Close asChild>
              <Button variant="quiet">Cancel</Button>
            </Dialog.Close>
          </div>
    </BottomDialog>
  )
}

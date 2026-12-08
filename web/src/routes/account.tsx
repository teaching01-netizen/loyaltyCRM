import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import * as Dialog from '@radix-ui/react-dialog'
import { api, del, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { MySession } from '../shared/api/types'
import { queryGate } from '../shared/ui/async'

// Your own sessions. A person signed in on a classroom desktop and a laptop needs
// to end the one they no longer have, without signing out of the one they hold.
export function AccountRoute() {
  const queryClient = useQueryClient()
  const [ending, setEnding] = useState<MySession | null>(null)

  const sessions = useQuery({
    queryKey: qk.mySessions(),
    queryFn: () => api<{ sessions: MySession[] }>('/account/sessions'),
  })

  const revoke = useMutation({
    mutationFn: (id: string) => del(`/account/sessions/${encodeURIComponent(id)}`),
    onSuccess: () => {
      setEnding(null)
      void queryClient.invalidateQueries({ queryKey: qk.mySessions() })
    },
  })

  const error = revoke.error instanceof ProblemError ? revoke.error.problem.detail : null

  return (
    <section className="max-w-[42rem]">
      <h1 className="text-xl">Where you are signed in</h1>
      <p className="mt-1 text-sub text-muted">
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
                    {session.this_session ? <span className="text-muted"> · </span> : null}
                    {session.this_session ? (
                      <span className="text-sub text-muted">this session</span>
                    ) : null}
                  </p>
                  <p className="num mt-0.5 text-sub text-muted">
                    {session.ip || 'unknown address'} · active {relative(session.last_seen_at)}
                  </p>
                </div>

                {session.this_session ? null : (
                  <button
                    type="button"
                    onClick={() => setEnding(session)}
                    disabled={revoke.isPending}
                    className="h-9 shrink-0 rounded-md px-3 text-sub text-red disabled:opacity-40"
                  >
                    End
                  </button>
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
    <Dialog.Root open onOpenChange={(open) => (open ? null : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-30 bg-ink/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[28rem] rounded-t-xl bg-surface p-6">
          <Dialog.Title className="text-md font-semibold text-ink">
            End {browser(session.user_agent)}?
          </Dialog.Title>
          <Dialog.Description className="mt-1 text-sub text-muted">
            That browser is signed out and has to sign in again. This browser stays
            signed in.
          </Dialog.Description>

          <div className="mt-6 flex items-center gap-3">
            <button
              type="button"
              onClick={() => onConfirm(session.session_id)}
              disabled={busy}
              className="h-10 flex-1 rounded-md bg-red-700 px-4 text-base font-medium text-surface disabled:opacity-60"
            >
              {busy ? 'Ending' : 'End that session'}
            </button>
            <Dialog.Close className="h-10 rounded-md px-4 text-base text-muted">
              Cancel
            </Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

import { useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'

import { signOutStudent } from '../shared/api/ops/session'
import { transitionStudentSession } from '../shared/api/keys'
import { useStudentPocket } from '../shared/student-data'
import { BagPanel, PocketGate } from '../shared/student-panels'
import { PointsPill } from '../shared/ui/student'

// What the student is holding and what they already received. Reachable from
// their own home, so a voucher does not require a live class token to find.
// The pocket frame (router) owns the shell, tab bar and data provider; the
// gate owns loading/error.
export function StudentBagRoute() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { balance } = useStudentPocket()

  return (
    <PocketGate needs={['bag']} loading="Loading bag" failed="Bag couldn't load">
      <div>
        <header className="flex items-start justify-between gap-3 pt-2">
          <div>
            <p className="text-sub text-secondary">
              Your redeemed rewards
            </p>
            <h1 className="mt-1 text-2xl font-semibold tracking-tight text-ink">Bag</h1>
          </div>
          <PointsPill value={balance} />
        </header>

        <BagPanel />

        <button
          type="button"
          onClick={() => {
            // End the local session on this client first (generation
            // advance + purge cancels in-flight reads and orphans old
            // mutation callbacks), then tell the server; navigate either
            // way so a failed logout POST never strands the old student.
            transitionStudentSession(queryClient)
            void signOutStudent()
              .catch(() => undefined)
              .finally(() => navigate('/student/login', { replace: true }))
          }}
          className="mt-2 flex min-h-touch items-center px-1 text-md text-secondary transition-colors hover:text-ink"
        >
          Sign out
        </button>

        <div className="pb-6" />
      </div>
    </PocketGate>
  )
}

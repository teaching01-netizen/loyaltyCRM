import { Link } from 'react-router-dom'
import { useStudentPocket } from '../shared/student-data'
import { BagPanel, PocketGate } from '../shared/student-panels'
import { WarwickPoints } from '../shared/ui/student'

// What the student is holding and what they already received. Reachable from
// their own home, so a voucher does not require a live class token to find.
// The pocket frame (router) owns the shell, tab bar and data provider; the
// gate owns loading/error.
export function StudentBagRoute() {
  const { balance } = useStudentPocket()

  return (
    <PocketGate needs={['bag']} loading="Loading bag" failed="Bag couldn't load">
      <div>
        <header className="flex flex-wrap items-center justify-between gap-3">
          <h1 className="text-2xl font-semibold text-ink">Bag</h1>
          <WarwickPoints value={balance} />
        </header>

        <BagPanel />

        <p className="mt-4 text-sub">
          <Link className="text-tealdeep underline" to="/student/devices">Your devices</Link>
        </p>

        <div className="pb-6" />
      </div>
    </PocketGate>
  )
}

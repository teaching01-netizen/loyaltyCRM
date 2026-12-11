import { useStudentPocket } from '../shared/student-data'
import { PocketGate, RewardsPanel } from '../shared/student-panels'
import { PointsPill } from '../shared/ui/student'

// A signed-in student's rewards, reachable from their own home rather than only
// from a code a teacher happened to be projecting. The pocket frame (router)
// owns the shell, tab bar and data provider; the gate owns loading/error.
export function StudentRewardsRoute() {
  const { balance } = useStudentPocket()

  return (
    <PocketGate needs={['catalogue']} loading="Loading rewards" failed="Rewards couldn't load">
      <div>
        <header className="flex items-start justify-between gap-3 pt-2">
          <div>
            <p className="text-sub text-secondary">
              Use your points
            </p>
            <h1 className="mt-1 text-2xl font-semibold tracking-tight text-ink">Rewards</h1>
          </div>
          <PointsPill value={balance} />
        </header>

        <RewardsPanel />

        <div className="pb-6" />
      </div>
    </PocketGate>
  )
}

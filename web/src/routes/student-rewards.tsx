import { useStudentPocket } from '../shared/student-data'
import { PocketGate, RewardsPanel } from '../shared/student-panels'
import { WarwickPoints } from '../shared/ui/student'

// A signed-in student's rewards, reachable from their own home rather than only
// from a code a teacher happened to be projecting. The pocket frame (router)
// owns the shell, tab bar and data provider; the gate owns loading/error.
export function StudentRewardsRoute() {
  const { balance } = useStudentPocket()

  return (
    <PocketGate needs={['catalogue', 'bag']} loading="Loading rewards" failed="Rewards couldn't load">
      <div>
        <header className="flex flex-wrap items-center justify-between gap-3">
          <h1 className="text-2xl font-semibold text-ink">Rewards</h1>
          <WarwickPoints value={balance} />
        </header>

        <RewardsPanel />

        <div className="pb-6" />
      </div>
    </PocketGate>
  )
}

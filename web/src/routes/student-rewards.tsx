import { useStudentPocket } from '../shared/student-data'
import { PocketGate, RewardsPanel } from '../shared/student-panels'
import { RichTextView } from '../shared/richtext/RichTextView'
import { PointsPill } from '../shared/ui/student'

// A signed-in student's rewards, reachable from their own home rather than only
// from a code a teacher happened to be projecting. The pocket frame (router)
// owns the shell, tab bar and data provider; the gate owns loading/error.
export function StudentRewardsRoute() {
  const { balance, catalogue } = useStudentPocket()
  const described = (catalogue.data?.rewards ?? []).filter((reward) => reward.description?.trim())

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

        {/* Rich descriptions render sanitized below the catalogue. The shared
            panel's detail sheet still shows the stored string as plain text. */}
        {described.length > 0 ? (
          <section aria-label="Reward details" className="mt-6 border-t border-line pt-4">
            {described.map((reward) => (
              <div key={reward.reward_id} className="mb-4 last:mb-0">
                <h2 className="text-base font-semibold text-ink">{reward.name}</h2>
                <RichTextView html={reward.description ?? ''} className="mt-1 text-base leading-relaxed text-body" />
              </div>
            ))}
          </section>
        ) : null}

        <div className="pb-6" />
      </div>
    </PocketGate>
  )
}

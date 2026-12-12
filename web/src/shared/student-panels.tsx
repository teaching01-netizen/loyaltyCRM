import { useState, type ReactNode } from 'react'
import { AnimatePresence, MotionConfig, motion } from 'motion/react'
import { formatDate, formatDateTime, formatPoints } from './format'
import { ProblemError } from './api/client'
import type { StudentBagRow, StudentReward } from './api/types'
import { studentProblemCopy } from './student-copy'
import { useStudentPocket } from './student-data'
import { BagSpot, CheckBadge, ErrorBanner, GiftSpot, PrimaryButton, ProgressBar, Skeleton, Spinner } from './ui/student'
import { Sheet } from './ui/sheet'
import { RichTextView } from './richtext/RichTextView'

// The two spending views, shared by the signed-in student's pages and by the
// page a QR token opens. Both read and mutate through the pocket provider
// (student-data.tsx), so copy, pending states and rollback can never
// diverge between surfaces — only the Capability kind the provider was
// mounted with differs.

export function RewardsPanel() {
  const { catalogue, balance, nearestReward, redeem, redeemReward, pendingRedeemIds, lastRedeemedRewardId } = useStudentPocket()

  const pendingFor = (rewardId: number) => pendingRedeemIds.includes(rewardId)

  const rewards = catalogue.data?.rewards ?? []
  const affordable = rewards.filter(
    (rw) => !rw.redeemed && (rw.points <= balance || pendingFor(rw.reward_id)),
  )
  const near = nearestReward
  const rest = rewards.filter((rw) => rw !== near && !affordable.includes(rw))

  const reservedName =
    lastRedeemedRewardId !== undefined
      ? rewards.find((rw) => rw.reward_id === lastRedeemedRewardId)?.name
      : undefined

  const redeemError = redeem.error ? studentProblemCopy(redeem.error, 'Could not continue. Try again') : null

  return (
    <div className="mt-5">
      {reservedName ? (
        <p role="status" className="mb-4 flex items-center gap-2 rounded-xl bg-subtle px-4 py-3 text-base font-medium text-ink">
          <CheckBadge size={22} />
          Reserved {reservedName} — pick up at the office
        </p>
      ) : null}

      {redeemError ? (
        <div className="mb-4">
          <ErrorBanner message={redeemError} />
        </div>
      ) : null}

      {rewards.length === 0 ? (
        <div className="mt-10 flex flex-col items-center text-center">
          <GiftSpot className="h-24 w-auto" />
          <p className="mt-4 text-base text-ink">No rewards to redeem yet</p>
          <p className="mt-1 text-base text-secondary">Rewards will appear here when the office adds them</p>
        </div>
      ) : null}

      {affordable.length > 0 ? (
        <section aria-label="Rewards you can redeem">
          <p className="text-base font-semibold text-secondary">Available to redeem</p>
          <ul className="mt-3 grid grid-cols-2 gap-3">
            {affordable.map((reward) => (
              <li key={reward.reward_id}>
                <RewardCard reward={reward} balance={balance} pending={pendingFor(reward.reward_id)} onRedeem={redeemReward} stateLine="Redeemable" stateClassName="font-medium text-tealdeep" />
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {near ? (
        <section aria-label="Next reward" className="mt-6">
          <p className="text-base font-semibold text-secondary">Almost there</p>
          <div className="mt-3">
            <RewardCard reward={near} balance={balance} pending={pendingFor(near.reward_id)} onRedeem={redeemReward} stateLine={formatPoints(near.points - balance) + ' more points'} featured />
          </div>
        </section>
      ) : null}

      {rest.length > 0 ? (
        <section aria-label="More rewards" className="mt-6">
          <p className="text-base font-semibold text-secondary">More rewards</p>
          <ul className="mt-3 grid grid-cols-2 gap-3">
            {rest.map((reward) => (
              <li key={reward.reward_id}>
                <RewardCard reward={reward} balance={balance} pending={pendingFor(reward.reward_id)} onRedeem={redeemReward} stateLine={reward.redeemed ? 'Yours' : formatPoints(reward.points - balance) + ' more points'} />
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

// RewardCard is the catalogue object: image-led (the slot is always there,
// even when the school uploaded no image, because a text row is not
// choosable), name, cost, and one honest state line. Tapping anywhere
// opens the detail sheet — the single redeem path.
function RewardCard({
  reward,
  balance,
  pending,
  onRedeem,
  stateLine,
  stateClassName,
  featured = false,
}: {
  reward: StudentReward
  balance: number
  pending: boolean
  onRedeem: (rewardId: number) => void
  stateLine: string
  stateClassName?: string
  featured?: boolean
}) {
  const ends = reward.redeemed ? undefined : endsOnLine(reward.ends_on)
  return (
    <RewardSheet
      reward={reward}
      balance={balance}
      pending={pending}
      onRedeem={onRedeem}
      trigger={
        <button type="button" aria-label={'View details for ' + reward.name} className="block w-full overflow-hidden rounded-2xl border border-line bg-surface text-left shadow-card">
          <span aria-hidden="true" className={'block w-full overflow-hidden bg-subtle ' + (featured ? 'h-44' : 'h-28')}>
            {reward.image_url ? (
              <img src={reward.image_url} alt="" loading="lazy" decoding="async" onError={(event) => event.currentTarget.remove()} className="h-full w-full object-cover" />
            ) : null}
          </span>
          <span className="block px-3.5 py-3">
            <span className={'block font-semibold leading-snug text-ink ' + (featured ? 'text-lg' : 'line-clamp-2 text-base')}>
              {reward.name}
            </span>
            <span className="num mt-1 block text-sub text-secondary">{formatPoints(reward.points)} points</span>
            {featured ? (
              <span className="mt-3 block">
                <ProgressBar value={balance} max={reward.points} label={reward.name} />
              </span>
            ) : null}
            <span className={'mt-1.5 block text-sub ' + (stateClassName ?? 'text-secondary')}>
              {pending ? (
                <span className="inline-flex items-center gap-1.5 text-tealdeep">
                  <Spinner />
                  <span>{'Reserving\u2026'}</span>
                </span>
              ) : (
                stateLine
              )}
            </span>
            {ends ? <span className="mt-0.5 block text-sub text-secondary">{ends}</span> : null}
          </span>
        </button>
      }
    />
  )
}

function endsOnLine(endsOn: string | undefined): string | undefined {
  if (!endsOn) return undefined
  const label = /^\d{4}-\d{2}-\d{2}$/.test(endsOn) ? formatDate(endsOn) : formatDateTime(endsOn)
  return label ? 'Ends ' + label : undefined
}

// RewardSheet binds one row to its detail sheet. Open state is local per
// row; Radix restores focus to the trigger (the row button) on close.
function RewardSheet({
  reward,
  balance,
  pending,
  onRedeem,
  trigger,
}: {
  reward: StudentReward
  balance: number
  pending: boolean
  onRedeem: (rewardId: number) => void
  trigger: ReactNode
}) {
  const [open, setOpen] = useState(false)
  return (
    <Sheet open={open} onOpenChange={setOpen} title={reward.name} trigger={trigger}>
      <RewardDetail
        reward={reward}
        balance={balance}
        pending={pending}
        onRedeem={() => {
          onRedeem(reward.reward_id)
          setOpen(false)
        }}
      />
    </Sheet>
  )
}

// RewardDetail is the sheet a row tap opens: image, description, exact cost
// and what the balance becomes — uncertainty resolved before the spend.
function RewardDetail({
  reward,
  balance,
  pending,
  onRedeem,
}: {
  reward: StudentReward
  balance: number
  pending: boolean
  onRedeem: () => void
}) {
  const short = reward.points - balance
  return (
    <div>
      <div aria-hidden="true" className="h-44 overflow-hidden rounded-2xl border border-line bg-subtle">
        {reward.image_url ? (
          <img src={reward.image_url} alt="" decoding="async" onError={(event) => event.currentTarget.remove()} className="h-full w-full object-cover" />
        ) : null}
      </div>
      <p className="mt-4 text-lg font-semibold leading-snug text-ink">{reward.name}</p>
      {reward.description ? (
        <RichTextView html={reward.description} className="mt-1.5 text-base leading-relaxed text-body" />
      ) : null}
      <div className="mt-4 flex items-baseline justify-between gap-4 text-base">
        <p className="num text-secondary">
          Cost <span className="font-semibold text-ink">{formatPoints(reward.points)}</span> points
        </p>
        <p className="num text-secondary">
          {reward.redeemed ? (
            'Reserved'
          ) : short > 0 ? (
            <>
              <span className="font-semibold text-ink">{formatPoints(short)}</span> more points
            </>
          ) : (
            <>
              Left: <span className="font-semibold text-ink">{formatPoints(balance - reward.points)}</span> points
            </>
          )}
        </p>
      </div>
      <div className="mt-5">
        {reward.redeemed ? (
          <PrimaryButton type="button" disabled>
            <span>Yours</span>
          </PrimaryButton>
        ) : short > 0 ? (
          <PrimaryButton type="button" disabled>
            <span>Not enough points</span>
          </PrimaryButton>
        ) : (
          <PrimaryButton type="button" onClick={onRedeem} pending={pending} pendingLabel="Reserving\u2026">
            <span>Redeem now</span>
          </PrimaryButton>
        )}
      </div>
    </div>
  )
}

export function BagPanel() {
  const { bag, cancel, cancelRedemption, pendingCancelIds } = useStudentPocket()

  const rows = bag.data?.bag ?? []
  const awaiting = rows.filter((row) => row.status === 'awaiting')
  const others = rows.filter((row) => row.status !== 'awaiting')
  const cancelError = cancel.error ? studentProblemCopy(cancel.error, 'Could not continue. Try again') : null

  return (
    <MotionConfig reducedMotion="user">
      <div className="mt-6">
      {cancelError ? (
        <div className="mb-4">
          <ErrorBanner message={cancelError} />
        </div>
      ) : null}

      {rows.length === 0 ? (
        <div className="mt-10 flex flex-col items-center text-center">
          <BagSpot className="h-24 w-auto" />
          <p className="mt-4 text-base text-ink">Nothing in your bag yet</p>
          <p className="mt-1 text-base text-secondary">Points you earn can be redeemed here</p>
        </div>
      ) : null}

      {awaiting.length > 0 ? (
        <>
          <p className="text-base font-semibold text-secondary">Pick up at the office</p>
          <div className="mt-3 flex flex-col gap-3">
            <AnimatePresence initial={false}>
              {awaiting.map((row) => (
                <motion.div key={row.redemption_id} layout exit={{ opacity: 0, height: 0 }} transition={{ duration: 0.2, ease: 'easeOut' }} className="overflow-hidden">
                  <div className="rounded-2xl border border-line bg-surface p-4 shadow-card">
                    <div className="flex items-start gap-3">
                      <CheckBadge size={32} />
                      <div className="min-w-0 flex-1">
                        <p className="text-md font-semibold leading-snug text-ink">{row.reward.name}</p>
                        <p className="mt-1 text-base leading-relaxed text-body">Pick up at the office, open 9:00–17:00</p>
                        <p className="num mt-1 text-sub text-secondary">Redeemed {relativeDays(row.at)}</p>
                      </div>
                    </div>
                    <div className="mt-3 border-t border-line pt-2">
                      <button type="button" onClick={() => cancelRedemption(row)} disabled={pendingCancelIds.includes(row.redemption_id)} className="flex min-h-touch items-center rounded-md px-1 text-base font-medium text-red disabled:opacity-40">
                        {pendingCancelIds.includes(row.redemption_id) ? <span>Cancelling…</span> : <span>Cancel</span>}
                      </button>
                    </div>
                  </div>
                </motion.div>
              ))}
            </AnimatePresence>
          </div>
        </>
      ) : null}

      {others.length > 0 ? (
        <>
          <p className="mt-6 text-base font-semibold text-secondary">Earlier</p>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {others.map((row, i) => (
              <li key={row.redemption_id} className={i > 0 ? 'border-t border-line' : ''}>
                <div className="px-4 py-3.5">
                  <p className="text-base text-body">{row.reward.name}</p>
                  <p className="num mt-0.5 text-sub text-secondary">{statusLabel(row.status)} · {relativeDays(row.at)}</p>
                </div>
              </li>
            ))}
          </ul>
        </>
      ) : null}
      </div>
    </MotionConfig>
  )
}

function statusLabel(status: StudentBagRow['status']): string {
  switch (status) {
    case 'delivered':
      return 'Received'
    case 'rejected':
      return 'Not approved'
    case 'cancelled':
      return 'Cancelled'
    default:
      return 'Awaiting pickup'
  }
}

function relativeDays(at: string): string {
  const then = new Date(at).getTime()
  if (Number.isNaN(then)) return ''
  const days = Math.floor((Date.now() - then) / 86_400_000)
  if (days <= 0) return 'Today'
  if (days === 1) return 'Yesterday'
  return days + ' days ago'
}

export type PocketNeed = 'catalogue' | 'bag' | 'home'

// PocketGate is the one pending/error gate for pocket pages: a skeleton
// while any needed snapshot loads, pocket-voiced error copy with retry when
// one fails, and children only when ready — never a blank page. A page
// declares which snapshots it needs (`needs`); the copy stays at the call
// site. A signed-in Home 401 is not shown here: the provider redirects to
// login instead, so it reads as pending until the redirect lands. Any other
// Home failure reaches the failed state below like every other snapshot.
export function PocketGate({
  needs,
  loading,
  failed,
  children,
}: {
  needs: PocketNeed[]
  loading: string
  failed: string
  children: ReactNode
}) {
  const pocket = useStudentPocket()
  const queries = needs.map((need) => pocket[need])
  // Any needed signed-in snapshot answering 401 is the provider's expiry
  // path redirecting to student login (Home/Bag/Rewards alike): read as
  // pending until the redirect lands, never as a retryable error. Scan-kind
  // 401s are not expiry and keep their inline/error state below.
  const expiring =
    pocket.signedIn &&
    queries.some((q) => q.isError && q.error instanceof ProblemError && q.error.problem.status === 401)
  const pending = queries.some((q) => q.isPending) || expiring
  const errored = !expiring && queries.some((q) => q.isError)

  if (pending) {
    return (
      <div>
        <Skeleton className="mt-6 h-7 w-24" />
        <Skeleton className="mt-4 h-24 w-full rounded-2xl" />
        <p className="mt-6 text-base text-secondary">{loading}</p>
      </div>
    )
  }

  if (errored) {
    return (
      <div className="mt-8">
        <p className="text-base text-ink">{failed}</p>
        <button
          type="button"
          onClick={() => void Promise.all(queries.map((q) => q.refetch()))}
          className="mt-2 min-h-touch text-base text-tealdeep"
        >
          Try again
        </button>
      </div>
    )
  }

  return <>{children}</>
}
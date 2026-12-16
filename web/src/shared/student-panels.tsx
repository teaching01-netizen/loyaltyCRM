import { Link, useSearchParams } from 'react-router-dom'
import { useState, type ReactNode } from 'react'
import { AnimatePresence, MotionConfig, motion } from 'motion/react'
import { formatDate, formatDateTime, formatPoints } from './format'
import { ProblemError } from './api/client'
import type { StudentBagRow, StudentReward } from './api/types'
import { studentIdParam, studentLogin } from './student-intent'
import { pickupInstructions, rewardDistance, studentProblemCopy } from './student-copy'
import { useStudentPocket } from './student-data'
import { BagSpot, CheckBadge, ErrorBanner, GiftIcon, GiftSpot, PrimaryButton, Skeleton, Spinner } from './ui/student'
import { Sheet } from './ui/sheet'
import { RichTextView } from './richtext/RichTextView'

// The two spending views, shared by the signed-in student's pages and by the
// page a QR token opens. Both read and mutate through the pocket provider
// (student-data.tsx), so copy, pending states and rollback can never
// diverge between surfaces — only the Capability kind the provider was
// mounted with differs.

export function RewardsPanel() {
  const { catalogue, bag, identity, fullLogin, balance, perClassPoints, pendingRedeemIds, redeem } = useStudentPocket()
  const [params, setParams] = useSearchParams()
  const selected = studentIdParam(params.get('reward'))
  const rewards = catalogue.data?.rewards ?? []
  const sorted = [...rewards].sort((a, b) => b.points - a.points)

  function select(id?: number) {
    const next = new URLSearchParams(params)
    if (id) next.set('reward', String(id))
    else next.delete('reward')
    setParams(next, { replace: true, preventScrollReset: true })
  }

  return (
    <div className="mt-5">
      {catalogue.isSuccess && params.has('reward') && !rewards.some(r => r.reward_id === selected) && (
        <div>
          <ErrorBanner message="This reward isn’t listed now. Check your bag or choose another reward." />
          <Link className="student-secondary" to={fullLogin ? '/student/bag' : studentLogin('bag')}>{fullLogin ? 'View bag' : 'Sign in to view bag'}</Link>
          <button className="min-h-touch text-tealdeep" onClick={() => select()}>Back to rewards</button>
        </div>
      )}
      {rewards.length === 0 ? (
        <div className="mt-10 flex flex-col items-center text-center">
          <GiftSpot className="h-24 w-auto" />
          <p className="mt-4 text-base text-ink">No rewards to redeem yet</p>
          <p className="mt-1 text-base text-secondary">Rewards will appear here when the office adds them</p>
        </div>
      ) : null}

      {sorted.length > 0 ? (
        <section aria-label="Rewards">
          <ul className="reward-grid mt-3 grid gap-3">
            {sorted.map((reward) => {
              const delivered = bag.data?.bag.some(row => row.reward.reward_id === reward.reward_id && row.status === 'delivered')
              const failed = redeem.isError && redeem.variables.rewardId === reward.reward_id
              const status = reward.redeemed ? delivered ? 'Received' : 'Redeemed'
                : failed && selected !== reward.reward_id ? 'Check your bag before retrying'
                : reward.points <= balance ? 'Ready to redeem' : rewardDistance(reward.points - balance, perClassPoints)
              return (
                <li key={identity?.student_id + ':' + reward.reward_id}>
                  <RewardCard reward={reward} status={status} pending={pendingRedeemIds.includes(reward.reward_id)}
                    open={selected === reward.reward_id} onOpenChange={open => select(open ? reward.reward_id : undefined)} />
                </li>
              )
            })}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

// Keep the slot and its aspect ratio when a photo is missing or fails.
function RewardImage({ url, large = false }: { url?: string; large?: boolean }) {
  const [failed, setFailed] = useState<string>()
  return (
    <span aria-hidden="true" className={`reward-image ${large ? 'reward-large' : ''}`}>
      {url && url !== failed ? (
        <img src={url} alt="" loading="lazy" decoding="async" onError={() => setFailed(url)} />
      ) : (
        <GiftIcon />
      )}
    </span>
  )
}

// RewardCard is the catalogue object: image-led (the slot is always there,
// even when the school uploaded no image, because a text row is not
// choosable), name, cost, and one honest state line. Tapping anywhere
// opens the detail sheet — the single redeem path.
function RewardCard({ reward, status, pending, open, onOpenChange }: {
  reward: StudentReward; status: string; pending: boolean; open: boolean; onOpenChange: (open: boolean) => void
}) {
  const ends = reward.redeemed ? undefined : endsOnLine(reward.ends_on)
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title={reward.name}
      trigger={
        <button type="button" aria-label={`View details for ${reward.name}, ${formatPoints(reward.points)} points, ${status}`} className="reward-card flex h-full w-full flex-col overflow-hidden rounded-2xl bg-surface text-left shadow-card">
          <RewardImage url={reward.image_url} />
          <span className="block w-full px-4 py-3.5">
            <span className="block font-semibold leading-snug text-ink line-clamp-2 text-base">
              {reward.name}
            </span>
            <span className="mt-1 block text-base tabular-nums text-secondary">{formatPoints(reward.points)} points</span>
            <span className={'mt-1.5 block text-sub ' + (status === 'Ready to redeem' ? 'font-medium text-tealdeep' : 'text-secondary')}>
              {pending ? (
                <span className="inline-flex items-center gap-1.5 text-tealdeep">
                  <Spinner />
                  <span>Processing…</span>
                </span>
              ) : (
                status
              )}
            </span>
            {ends ? <span className="mt-0.5 block text-sub text-secondary">{ends}</span> : null}
          </span>
        </button>
      }
    >
      <RewardDetail reward={reward} status={status} />
    </Sheet>
  )
}

function endsOnLine(endsOn: string | undefined): string | undefined {
  if (!endsOn) return undefined
  const label = /^\d{4}-\d{2}-\d{2}$/.test(endsOn) ? formatDate(endsOn) : formatDateTime(endsOn)
  return label ? 'Ends ' + label : undefined
}

// The URL remembers what to show. Confirmation stays local to this
// mount, identity and cost: following a link can never replay a spend.
function RewardDetail({ reward, status }: { reward: StudentReward; status: string }) {
  const { fullLogin, identity, balance, bag, redeem, redeemReward } = useStudentPocket()
  const [reviewedCost, setReviewedCost] = useState<number>()
  const confirm = reviewedCost === reward.points
  const [submitted, setSubmitted] = useState(false)
  const current = submitted && redeem.variables?.rewardId === reward.reward_id
  const pending = redeem.variables?.rewardId === reward.reward_id && redeem.isPending
  const success = current && redeem.isSuccess
  const failure = current && redeem.isError
  const cost = formatPoints(reward.points)
  const bagLink = <Link className="student-secondary" to={fullLogin ? '/student/bag' : studentLogin('bag')}>{fullLogin ? 'View bag' : 'Sign in to view bag'}</Link>
  return (
    <div>
      {identity && <p className="mb-3 text-base">{identity.nickname || identity.full_name} · <span className="whitespace-nowrap font-mono">{identity.wcode}</span></p>}
      {success ? (
        <div role="status">
          <h3 className="text-lg">Redeemed {reward.name}</h3>
          <p>{formatPoints(redeem.data.points ?? reward.points)} points spent · {formatPoints(redeem.data.balance)} points left</p>
          <p className="mt-3">{pickupInstructions(bag.data)}</p>
          {bagLink}
        </div>
      ) : pending ? (
        <p className="flex min-h-touch items-center gap-2" role="status"><Spinner /> Redeeming…</p>
      ) : (
        <>
          {!confirm && !failure && (
            <>
              <RewardImage url={reward.image_url} large />
              {reward.description && <RichTextView html={reward.description} className="mt-1.5 text-base leading-relaxed text-body" />}
            </>
          )}
          {reviewedCost !== undefined && !confirm && <ErrorBanner message="The cost changed. Check the new cost before redeeming." />}
          {failure && (
            <div>
              <ErrorBanner message={studentProblemCopy(redeem.error, 'Couldn’t confirm redemption. Check your bag before trying again.')} />
              {!reward.redeemed && bagLink}
            </div>
          )}
          {!reward.redeemed && reward.ends_on && <p className="mt-2 text-secondary">{endsOnLine(reward.ends_on)}</p>}
          <p className="mt-4 tabular-nums text-secondary">Cost: {cost} points · Balance: {formatPoints(balance)} points</p>
          <div className="mt-4">
            {reward.redeemed ? (
              <>
                <p>{status} · One per student. Check your bag for details.</p>
                {bagLink}
              </>
            ) : reward.points > balance ? (
              <>
                <p>{status}</p>
                <p className="mt-2 text-secondary">Check in to eligible classes to earn more points.</p>
              </>
            ) : !fullLogin ? (
              <>
                <p>Protect your points with the six digits after W and your registered phone. You’ll return here to confirm.</p>
                <Link className="student-secondary" to={studentLogin('rewards', reward.reward_id)}>Sign in to redeem</Link>
              </>
            ) : (
              <>
                <p className="mb-3">After redemption: {formatPoints(balance - reward.points)} points left</p>
                {confirm ? (
                  <>
                    <p role="status" className="mb-3">Redeem {reward.name}? {pickupInstructions(bag.data)}</p>
                    <PrimaryButton type="button" onClick={() => {
                      setSubmitted(true)
                      setReviewedCost(undefined)
                      redeemReward(reward.reward_id, { confirmedCost: reward.points })
                    }}>Spend {cost} points</PrimaryButton>
                    <button className="student-secondary w-full" type="button" onClick={() => setReviewedCost(undefined)}>Go back</button>
                  </>
                ) : (
                  <PrimaryButton type="button" onClick={() => setReviewedCost(reward.points)}>Redeem now</PrimaryButton>
                )}
              </>
            )}
          </div>
        </>
      )}
    </div>
  )
}

export function BagPanel() {
  const { bag, cancel, cancelRedemption, pendingCancelIds, redeem } = useStudentPocket()

  const rows = bag.data?.bag ?? []
  const awaiting = rows.filter((row) => row.status === 'awaiting')
  const others = rows.filter((row) => row.status !== 'awaiting')
  const cancelError = cancel.error ? studentProblemCopy(cancel.error, 'Couldn’t confirm cancellation. Check the item status before trying again.') : null

  return (
    <MotionConfig reducedMotion="user">
      <div className="mt-6">
      {redeem.isError && <ErrorBanner message={studentProblemCopy(redeem.error, 'Couldn’t confirm redemption. Check your bag or try again in Rewards.')} />}
      {cancelError && !awaiting.some(row => row.redemption_id === cancel.variables?.row.redemption_id) ? (
        <div className="mb-4">
          <ErrorBanner message={cancelError} />
        </div>
      ) : null}

      {pendingCancelIds.length > 0 && <p role="status">Cancelling… Checking the refund.</p>}
      {rows.length === 0 && pendingCancelIds.length === 0 ? (
        <div className="mt-10 flex flex-col items-center text-center">
          <BagSpot className="h-24 w-auto" />
          <p className="mt-4 text-base text-ink">Nothing in your bag yet</p>
          <p className="mt-1 text-base text-secondary">Redeem a reward to add it here.</p>
          <Link className="student-secondary w-full" to="/student/rewards">View rewards</Link>
        </div>
      ) : null}

      {awaiting.length > 0 ? (
        <>
          <p className="text-lg font-semibold text-ink">{pickupInstructions(bag.data)}</p>
          <div className="mt-3 flex flex-col gap-3">
            <AnimatePresence initial={false}>
              {awaiting.map((row) => (
                <motion.div key={row.redemption_id} layout exit={{ opacity: 0, height: 0 }} transition={{ duration: 0.2, ease: 'easeOut' }} className="overflow-hidden">
                  <div className="pickup-ticket rounded-2xl border border-line bg-surface p-4 shadow-card">
                    <div className="flex items-start gap-3">
                      <CheckBadge size={32} />
                      <div className="min-w-0 flex-1">
                        <p className="text-md font-semibold leading-snug text-ink">{row.reward.name}</p>
                        <p className="mt-1 text-base text-secondary">{formatPoints(row.points)} points</p>
                        <p className="mt-1 text-sub text-secondary">Redeemed {relativeDays(row.at)}</p>
                      </div>
                    </div>
                    <p className="mt-3 text-sub text-secondary">Cancel before pickup to get {formatPoints(row.points)} points back.</p>
                    {cancelError && cancel.variables?.row.redemption_id === row.redemption_id && <ErrorBanner message={cancelError} />}
                    <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-dashed border-line pt-2">
                      <span className="font-medium text-ink">Awaiting pickup</span>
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
          <p className="mt-6 text-lg font-semibold text-ink">Earlier</p>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {others.map((row, i) => (
              <li key={row.redemption_id} className={i > 0 ? 'border-t border-line' : ''}>
                <div className="px-4 py-3.5">
                  <p className="text-base text-body">{row.reward.name}</p>
                  <p className="mt-0.5 text-sub text-secondary">{statusLabel(row.status)} · Redeemed {relativeDays(row.at)}</p>
                  {row.reason?.trim() && <p className="mt-1 text-base">{row.reason}</p>}
                  <p className="mt-1 text-sub text-secondary">
                    {formatPoints(row.points)} points {row.status === 'delivered' ? 'spent. If you didn’t receive it, ask at the office.'
                      : row.status === 'rejected' ? 'refunded. Ask at the office if you need help.' : 'refunded. You can choose another reward.'}
                  </p>
                </div>
              </li>
            ))}
          </ul>
          <Link className="student-secondary" to="/student/rewards">View rewards</Link>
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
        <p role="status" className="mt-6 text-base text-secondary">{loading}</p>
      </div>
    )
  }

  if (errored) {
    return (
      <div className="mt-8">
        <p role="alert" className="text-base text-ink">{failed}</p>
        <p className="mt-2 text-secondary">{studentProblemCopy(queries.find(q => q.isError)?.error, 'Check your connection, then try again.')}</p>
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
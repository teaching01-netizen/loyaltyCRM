import { useState, type ReactNode } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { formatPoints } from './format'
import type { StudentBagRow, StudentCatalogue, StudentReward } from './api/types'
import { problemInThai } from './student-copy'
import { useStudentData, type StudentSurface } from './student-data'
import { CheckBadge, ErrorBanner, PrimaryButton, ProgressBar, Sheet, Spinner } from './ui/student'

// The two spending views, shared by the signed-in student's pages and by the
// page a QR token opens. Both read and mutate through the student data
// module (student-data.ts), so copy, pending states and rollback can never
// diverge between surfaces — only the base path differs.
//
// `surface.base` is the API prefix (`/checkin/{token}` or `/student`), and
// `surface.profilePath` is where the bag reads from (`.../me` or
// `/student/bag`).

// rewardImage is the reward's slot. An empty url keeps the slot, because a row
// of text with no image is a row a student cannot choose with their eyes.
function rewardImage(url: string | undefined, size: number) {
  return (
    <div
      aria-hidden="true"
      className="shrink-0 overflow-hidden rounded-lg border border-line bg-subtle"
      style={{ width: size, height: size }}
    >
      {url ? (
        <img
          src={url}
          alt=""
          loading="lazy"
          decoding="async"
          onError={(event) => event.currentTarget.remove()}
          className="h-full w-full object-cover"
        />
      ) : null}
    </div>
  )
}

// nearestRewardOf is the closest reward the student cannot afford yet, within the
// five classes the copy can say without becoming a wall.
export function nearestRewardOf(catalogue?: StudentCatalogue): StudentCatalogue['rewards'][number] | null {
  if (!catalogue) {
    return null
  }

  let best: StudentCatalogue['rewards'][number] | null = null
  for (const reward of catalogue.rewards) {
    if (reward.redeemed || !reward.insufficient_point) {
      continue
    }
    if (best === null || reward.points < best.points) {
      best = reward
    }
  }
  return best
}

export function RewardsPanel({ surface }: { surface: StudentSurface }) {
  const { catalogue, balance, redeem, redeemReward } = useStudentData(surface)

  const pendingFor = (rewardId: number) => redeem.isPending && redeem.variables === rewardId

  if (catalogue.isPending) {
    return (
      <p lang="th" className="mt-8 text-base text-muted">
        กำลังโหลดรางวัล
      </p>
    )
  }

  if (catalogue.isError) {
    return (
      <div className="mt-8">
        <p lang="th" className="text-base text-ink">
          โหลดรางวัลไม่ได้
        </p>
        <button type="button" onClick={() => void catalogue.refetch()} className="mt-2 min-h-[44px] text-base text-blue">
          ลองอีกครั้ง
        </button>
      </div>
    )
  }

  const rewards = catalogue.data.rewards
  // Affordability derives from the live balance, not the server flag: after
  // an optimistic spend the flag would be one step behind the money. The
  // in-flight row is exempt: it stays in place, spinner showing, until the
  // server confirms (then it flips to redeemed) or refuses (balance rolls
  // back and it simply remains affordable).
  const pendingId = redeem.isPending ? redeem.variables : undefined
  const affordable = rewards.filter(
    (rw) => !rw.redeemed && (rw.points <= balance || rw.reward_id === pendingId),
  )
  const near = rewards.reduce<StudentReward | null>(
    (best, rw) =>
      rw.redeemed || rw.points <= balance || rw.reward_id === pendingId
        ? best
        : best === null || rw.points < best.points
          ? rw
          : best,
    null,
  )
  const rest = rewards.filter((rw) => rw !== near && !affordable.includes(rw))

  const reservedName =
    redeem.isSuccess && redeem.variables !== undefined
      ? rewards.find((rw) => rw.reward_id === redeem.variables)?.name
      : undefined

  const redeemError = redeem.error ? problemInThai(redeem.error, 'ทำต่อไม่ได้ ลองอีกครั้ง') : null

  return (
    <div className="mt-5">
      {reservedName ? (
        <p lang="th" role="status" className="mb-4 flex items-center gap-2 rounded-xl bg-bluesoft px-4 py-3 text-base font-medium text-ink">
          <CheckBadge size={22} />
          จอง {reservedName} แล้ว รับได้ที่ออฟฟิศ
        </p>
      ) : null}

      {redeemError ? (
        <div className="mb-4">
          <ErrorBanner message={redeemError} />
        </div>
      ) : null}

      {rewards.length === 0 ? (
        <div className="mt-8">
          <p lang="th" className="text-base text-ink">
            ยังไม่มีรางวัลให้แลก
          </p>
          <p lang="th" className="mt-1 text-base text-muted">
            รางวัลจะขึ้นที่นี่เมื่อออฟฟิศเพิ่มให้
          </p>
        </div>
      ) : null}

      {affordable.length > 0 ? (
        <section aria-label="รางวัลที่แลกได้">
          <p lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            แลกได้เลย
          </p>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {affordable.map((reward, i) => (
              <li key={reward.reward_id} className={i > 0 ? 'border-t border-line' : ''}>
                <div className="flex items-center gap-3 px-4 py-3.5">
                  <RewardSheet
                    reward={reward}
                    balance={balance}
                    pending={pendingFor(reward.reward_id)}
                    onRedeem={redeemReward}
                    trigger={
                      <button
                        type="button"
                        aria-label={`ดูรายละเอียด ${reward.name}`}
                        className="flex min-w-0 flex-1 items-center gap-3 text-left"
                      >
                        {rewardImage(reward.image_url, 52)}
                        <span className="min-w-0 flex-1">
                          <span lang="th" className="block truncate text-md font-semibold text-ink">
                            {reward.name}
                          </span>
                          <span className="num mt-0.5 block text-sub text-muted">{formatPoints(reward.points)} คะแนน</span>
                        </span>
                      </button>
                    }
                  />
                  <button
                    type="button"
                    onClick={() => redeemReward(reward.reward_id)}
                    disabled={pendingFor(reward.reward_id)}
                    className="flex min-h-11 shrink-0 items-center gap-1.5 rounded-lg bg-ink px-5 text-base font-medium text-surface transition-opacity disabled:opacity-40"
                  >
                    {pendingFor(reward.reward_id) ? (
                      <>
                        <Spinner />
                        <span lang="th">กำลังจอง…</span>
                      </>
                    ) : (
                      <span lang="th">แลก</span>
                    )}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {near ? (
        <section aria-label="รางวัลใกล้ถึง" className="mt-6">
          <p lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            ใกล้ถึงแล้ว
          </p>
          <RewardSheet
            reward={near}
            balance={balance}
            pending={pendingFor(near.reward_id)}
            onRedeem={redeemReward}
            trigger={
              <button
                type="button"
                aria-label={`ดูรายละเอียด ${near.name}`}
                className="mt-3 block w-full rounded-2xl border border-line bg-surface p-4 text-left shadow-[0_1px_3px_rgb(0_0_0/0.05)]"
              >
                <span className="flex items-center gap-3.5">
                  {rewardImage(near.image_url, 64)}
                  <span className="min-w-0 flex-1">
                    <span lang="th" className="block text-lg font-semibold leading-snug text-ink">
                      {near.name}
                    </span>
                    <span className="num mt-1 block text-sub text-muted">{formatPoints(near.points)} คะแนน</span>
                  </span>
                </span>
                <span className="mt-3.5 block">
                  <ProgressBar value={balance} max={near.points} label={near.name} />
                </span>
                {near.classes_away > 0 ? (
                  <span lang="th" className="mt-2.5 block text-base font-medium text-blue">
                    อีก {near.classes_away} คลาส
                  </span>
                ) : (
                  <span lang="th" className="num mt-2.5 block text-base text-muted">
                    อีก {formatPoints(near.points - balance)} คะแนน
                  </span>
                )}
              </button>
            }
          />
        </section>
      ) : null}

      {rest.length > 0 ? (
        <section aria-label="รางวัลอื่น ๆ" className="mt-6">
          <p lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            รางวัลอื่น ๆ
          </p>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {rest.map((reward, i) => (
              <li key={reward.reward_id} className={i > 0 ? 'border-t border-line' : ''}>
                <RewardSheet
                  reward={reward}
                  balance={balance}
                  pending={pendingFor(reward.reward_id)}
                  onRedeem={redeemReward}
                  trigger={
                    <button
                      type="button"
                      aria-label={`ดูรายละเอียด ${reward.name}`}
                      className="flex w-full items-center gap-3 px-4 py-3.5 text-left"
                    >
                      {rewardImage(reward.image_url, 48)}
                      <span className="min-w-0 flex-1">
                        <span lang="th" className="block truncate text-base text-body">
                          {reward.name}
                        </span>
                        <span lang="th" className="mt-0.5 block text-sub text-muted">
                          {reward.redeemed ? 'มีแล้ว' : `อีก ${formatPoints(reward.points - balance)} คะแนน`}
                        </span>
                      </span>
                    </button>
                  }
                />
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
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
          <img
            src={reward.image_url}
            alt=""
            decoding="async"
            onError={(event) => event.currentTarget.remove()}
            className="h-full w-full object-cover"
          />
        ) : null}
      </div>
      <p lang="th" className="mt-4 text-lg font-semibold leading-snug text-ink">
        {reward.name}
      </p>
      {reward.description ? (
        <p lang="th" className="mt-1.5 text-base leading-relaxed text-body">
          {reward.description}
        </p>
      ) : null}
      <div className="mt-4 flex items-baseline justify-between gap-4 text-base">
        <p className="num text-muted">
          ใช้ <span className="font-semibold text-ink">{formatPoints(reward.points)}</span> คะแนน
        </p>
        <p lang="th" className="num text-muted">
          {reward.redeemed ? (
            'จองไว้แล้ว'
          ) : short > 0 ? (
            <>
              อีก <span className="font-semibold text-ink">{formatPoints(short)}</span> คะแนน
            </>
          ) : (
            <>
              คงเหลือ <span className="font-semibold text-ink">{formatPoints(balance - reward.points)}</span> คะแนน
            </>
          )}
        </p>
      </div>
      <div className="mt-5">
        {reward.redeemed ? (
          <PrimaryButton type="button" disabled>
            <span lang="th">มีแล้ว</span>
          </PrimaryButton>
        ) : short > 0 ? (
          <PrimaryButton type="button" disabled>
            <span lang="th">คะแนนไม่พอ</span>
          </PrimaryButton>
        ) : (
          <PrimaryButton type="button" onClick={onRedeem} pending={pending} pendingLabel="กำลังจอง…">
            <span lang="th">แลกเลย</span>
          </PrimaryButton>
        )}
      </div>
    </div>
  )
}

export function BagPanel({ surface }: { surface: StudentSurface }) {
  const { bag, cancel } = useStudentData(surface)

  if (bag.isPending) {
    return (
      <p lang="th" className="mt-8 text-base text-muted">
        กำลังโหลดกระเป๋า
      </p>
    )
  }

  if (bag.isError) {
    return (
      <div className="mt-8">
        <p lang="th" className="text-base text-ink">
          โหลดกระเป๋าไม่ได้
        </p>
        <button type="button" onClick={() => void bag.refetch()} className="mt-2 min-h-[44px] text-base text-blue">
          ลองอีกครั้ง
        </button>
      </div>
    )
  }

  const awaiting = bag.data.bag.filter((row) => row.status === 'awaiting')
  const others = bag.data.bag.filter((row) => row.status !== 'awaiting')
  const cancelError = cancel.error ? problemInThai(cancel.error, 'ทำต่อไม่ได้ ลองอีกครั้ง') : null

  return (
    <div className="mt-6">
      {cancelError ? (
        <div className="mb-4">
          <ErrorBanner message={cancelError} />
        </div>
      ) : null}

      {bag.data.bag.length === 0 ? (
        <div className="mt-2">
          <p lang="th" className="text-base text-ink">
            ยังไม่มีอะไรในกระเป๋า
          </p>
          <p lang="th" className="mt-1 text-base text-muted">
            คะแนนที่ได้จะแลกเป็นรางวัลได้ที่นี่
          </p>
        </div>
      ) : null}

      {awaiting.length > 0 ? (
        <>
          <p lang="th" className="text-sub font-semibold uppercase tracking-wide text-muted">
            รอรับที่ออฟฟิศ
          </p>
          <div className="mt-3 flex flex-col gap-3">
            <AnimatePresence initial={false}>
              {awaiting.map((row) => (
                <motion.div
                  key={row.redemption_id}
                  layout
                  exit={{ opacity: 0, height: 0 }}
                  transition={{ duration: 0.2, ease: 'easeOut' }}
                  className="overflow-hidden"
                >
                  <div className="rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.04)]">
                    <div className="flex items-start gap-3">
                      <CheckBadge size={32} />
                      <div className="min-w-0 flex-1">
                        <p lang="th" className="text-md font-semibold leading-snug text-ink">
                          {row.reward.name}
                        </p>
                        <p lang="th" className="mt-1 text-base leading-relaxed text-body">
                          รอรับที่ออฟฟิศ เปิด 9:00 ถึง 17:00
                        </p>
                        <p lang="th" className="num mt-1 text-sub text-muted">
                          แลกเมื่อ {relativeDays(row.at)}
                        </p>
                      </div>
                    </div>
                    <div className="mt-3 border-t border-line pt-2">
                      <button
                        type="button"
                        onClick={() => cancel.mutate(row)}
                        disabled={cancel.isPending && cancel.variables?.redemption_id === row.redemption_id}
                        className="flex min-h-[44px] items-center rounded-md px-1 text-base font-medium text-red disabled:opacity-40"
                      >
                        {cancel.isPending && cancel.variables?.redemption_id === row.redemption_id ? (
                          <span lang="th">กำลังยกเลิก…</span>
                        ) : (
                          <span lang="th">ยกเลิก</span>
                        )}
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
          <p lang="th" className="mt-6 text-sub font-semibold uppercase tracking-wide text-muted">
            ก่อนหน้านี้
          </p>
          <ul className="mt-3 overflow-hidden rounded-2xl border border-line bg-surface">
            {others.map((row, i) => (
              <li key={row.redemption_id} className={i > 0 ? 'border-t border-line' : ''}>
                <div className="px-4 py-3.5">
                  <p lang="th" className="text-base text-body">
                    {row.reward.name}
                  </p>
                  <p lang="th" className="num mt-0.5 text-sub text-muted">
                    {statusLabel(row.status)} · {relativeDays(row.at)}
                  </p>
                </div>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </div>
  )
}

function statusLabel(status: StudentBagRow['status']): string {
  switch (status) {
    case 'delivered':
      return 'รับแล้ว'
    case 'rejected':
      return 'ไม่อนุมัติ'
    case 'cancelled':
      return 'ยกเลิกแล้ว'
    default:
      return 'รอรับ'
  }
}

function relativeDays(at: string): string {
  const then = new Date(at).getTime()
  if (Number.isNaN(then)) {
    return ''
  }
  const days = Math.floor((Date.now() - then) / 86_400_000)
  if (days <= 0) {
    return 'วันนี้'
  }
  if (days === 1) {
    return 'เมื่อวาน'
  }
  return `${days} วันที่แล้ว`
}
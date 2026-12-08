import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, del } from './api/client'
import { formatPoints } from './format'
import type { StudentBagRow, StudentCatalogue, StudentProfile } from './api/types'
import { problemInThai } from './student-copy'
import { CheckBadge, ErrorBanner, ProgressBar } from './ui/student'

// The two spending views, shared by the signed-in student's home pages and by
// the page a QR token opens. Only the base path differs: a token route carries
// the class, a signed-in route carries the session. The copy and the states
// must not diverge, so they live here once.
//
// `base` is the API prefix (`/checkin/{token}` or `/student`), and
// `profilePath` is where the bag reads from (`.../me` or `/student/bag`).
export type PanelProps = {
  base: string
  profilePath: string
  balance: number
  onBalance: (balance: number) => void
}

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

export function RewardsPanel({ base, balance, onBalance }: PanelProps) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)
  const [reserved, setReserved] = useState<string | null>(null)

  const catalogue = useQuery({
    queryKey: ['panels', base, 'rewards'],
    queryFn: () => api<StudentCatalogue>(`${base}/rewards`),
  })

  const redeem = useMutation({
    mutationFn: (rewardId: number) => post<{ balance: number }>(`${base}/redeem`, { reward_id: rewardId }),
    onSuccess: (data, rewardId) => {
      const reward = catalogue.data?.rewards.find((rw) => rw.reward_id === rewardId)
      setError(null)
      setReserved(reward?.name ?? null)
      // The spend returns the authoritative balance, so the header agrees
      // without waiting for a reload.
      onBalance(data.balance)
      void queryClient.invalidateQueries({ queryKey: ['panels', base, 'rewards'] })
      void queryClient.invalidateQueries({ queryKey: ['panels', base, 'profile'] })
      void queryClient.invalidateQueries({ queryKey: ['student', 'home'] })
    },
    onError: (err) => {
      setReserved(null)
      setError(problemInThai(err, 'ทำต่อไม่ได้ ลองอีกครั้ง'))
    },
  })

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
        <button type="button" onClick={() => catalogue.refetch()} className="mt-2 text-base text-blue">
          ลองอีกครั้ง
        </button>
      </div>
    )
  }

  const affordable = catalogue.data.rewards.filter((rw) => !rw.redeemed && !rw.insufficient_point)
  const near = catalogue.data.rewards.reduce<StudentCatalogue['rewards'][number] | null>(
    (best, rw) =>
      rw.redeemed || !rw.insufficient_point
        ? best
        : best === null || rw.points < best.points
          ? rw
          : best,
    null,
  )
  const rest = catalogue.data.rewards.filter((rw) => rw !== near && !affordable.includes(rw))

  if (catalogue.data.rewards.length === 0) {
    return (
      <div className="mt-8">
        <p lang="th" className="text-base text-ink">
          ยังไม่มีรางวัลให้แลก
        </p>
        <p lang="th" className="mt-1 text-base text-muted">
          รางวัลจะขึ้นที่นี่เมื่อออฟฟิศเพิ่มให้
        </p>
      </div>
    )
  }

  return (
    <div className="mt-5">
      {reserved ? (
        <p lang="th" role="status" className="mb-4 flex items-center gap-2 rounded-xl bg-bluesoft px-4 py-3 text-base font-medium text-ink">
          <CheckBadge size={22} />
          จอง {reserved} แล้ว รับได้ที่ออฟฟิศ
        </p>
      ) : null}

      {error ? (
        <div className="mb-4">
          <ErrorBanner message={error} />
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
                  {rewardImage(reward.image_url, 52)}
                  <div className="min-w-0 flex-1">
                    <p lang="th" className="truncate text-md font-semibold text-ink">
                      {reward.name}
                    </p>
                    <p className="num mt-0.5 text-sub text-muted">{formatPoints(reward.points)} คะแนน</p>
                  </div>
                  <button
                    type="button"
                    onClick={() => redeem.mutate(reward.reward_id)}
                    disabled={redeem.isPending}
                    className="h-10 shrink-0 rounded-lg bg-ink px-5 text-base font-medium text-surface transition-opacity disabled:opacity-40"
                  >
                    แลก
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
          <div className="mt-3 rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.05)]">
            <div className="flex items-center gap-3.5">
              {rewardImage(near.image_url, 64)}
              <div className="min-w-0 flex-1">
                <p lang="th" className="text-lg font-semibold leading-snug text-ink">
                  {near.name}
                </p>
                <p className="num mt-1 text-sub text-muted">{formatPoints(near.points)} คะแนน</p>
              </div>
            </div>
            <div className="mt-3.5">
              <ProgressBar value={balance} max={near.points} label={near.name} />
            </div>
            {near.classes_away > 0 ? (
              <p lang="th" className="mt-2.5 text-base font-medium text-blue">
                อีก {near.classes_away} คลาส
              </p>
            ) : (
              <p lang="th" className="num mt-2.5 text-base text-muted">
                อีก {formatPoints(near.points - balance)} คะแนน
              </p>
            )}
          </div>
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
                <div className="flex items-center gap-3 px-4 py-3.5">
                  {rewardImage(reward.image_url, 48)}
                  <div className="min-w-0 flex-1">
                    <p lang="th" className="truncate text-base text-body">
                      {reward.name}
                    </p>
                    <p lang="th" className="mt-0.5 text-sub text-muted">
                      {reward.redeemed ? 'มีแล้ว' : `อีก ${formatPoints(reward.points - balance)} คะแนน`}
                    </p>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

export function BagPanel({ base, profilePath, onBalance }: PanelProps) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)

  const profile = useQuery({
    queryKey: ['panels', base, 'profile'],
    queryFn: () => api<StudentProfile>(profilePath),
  })

  const cancel = useMutation({
    mutationFn: (redemptionId: number) => del<{ balance: number }>(`${base}/redemptions/${redemptionId}`),
    onSuccess: (data) => {
      setError(null)
      onBalance(data.balance)
      void queryClient.invalidateQueries({ queryKey: ['panels', base, 'profile'] })
      void queryClient.invalidateQueries({ queryKey: ['panels', base, 'rewards'] })
      void queryClient.invalidateQueries({ queryKey: ['student', 'home'] })
    },
    onError: (err) => {
      setError(problemInThai(err, 'ทำต่อไม่ได้ ลองอีกครั้ง'))
    },
  })

  if (profile.isPending) {
    return (
      <p lang="th" className="mt-8 text-base text-muted">
        กำลังโหลดกระเป๋า
      </p>
    )
  }

  if (profile.isError) {
    return (
      <div className="mt-8">
        <p lang="th" className="text-base text-ink">
          โหลดกระเป๋าไม่ได้
        </p>
        <button type="button" onClick={() => profile.refetch()} className="mt-2 text-base text-blue">
          ลองอีกครั้ง
        </button>
      </div>
    )
  }

  const awaiting = profile.data.bag.filter((row) => row.status === 'awaiting')
  const others = profile.data.bag.filter((row) => row.status !== 'awaiting')

  return (
    <div className="mt-6">
      {error ? (
        <div className="mb-4">
          <ErrorBanner message={error} />
        </div>
      ) : null}

      {profile.data.bag.length === 0 ? (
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
          <div className="mt-3 space-y-3">
            {awaiting.map((row) => (
              <div key={row.redemption_id} className="rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.04)]">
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
                    onClick={() => {
                      if (window.confirm(`ยกเลิกการจอง ${row.reward.name} ใช่ไหม คะแนนจะคืนให้`)) {
                        cancel.mutate(row.redemption_id)
                      }
                    }}
                    disabled={cancel.isPending}
                    className="flex min-h-[36px] items-center rounded-md px-1 text-base font-medium text-red disabled:opacity-40"
                  >
                    ยกเลิก
                  </button>
                </div>
              </div>
            ))}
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

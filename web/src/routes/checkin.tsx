import { useEffect, useState } from 'react'
import { useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, del, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import { formatPoints } from '../shared/format'
import type {
  CheckInInfo,
  PublicCheckIn,
  StudentBagRow,
  StudentCatalogue,
  StudentIdentity,
  StudentProfile,
} from '../shared/api/types'
import {
  Avatar,
  CheckBadge,
  ErrorBanner,
  Field,
  PrimaryButton,
  ProgressBar,
  Skeleton,
  StudentShell,
  UserIcon,
} from '../shared/ui/student'

type View = 'checkin' | 'rewards' | 'bag'

// The student surface. Public: the QR token is the capability, and the number
// proves who is standing in the corridor.
//
// One language, Thai. The prototype showed that duplicating every line in English
// doubled the page to say the same thing twice, and the audience is Thai
// students, so the page is Thai and nothing here is translated twice.
export function CheckInRoute() {
  const token = useParams().token ?? ''
  const [view, setView] = useState<View>('checkin')
  const [student, setStudent] = useState<StudentIdentity | null>(null)
  const [signInError, setSignInError] = useState<string | null>(null)

  const info = useQuery({
    queryKey: qk.checkin(token),
    queryFn: () => api<CheckInInfo>(`/checkin/${encodeURIComponent(token)}`),
    enabled: token.length > 0,
    retry: false,
  })

  // A reload keeps the student session, so the page restores it rather than
  // asking for the number again. A student who already identified is not asked
  // twice for the same day.
  const restored = useQuery({
    queryKey: qk.studentSession(token),
    queryFn: () => api<StudentProfile>(`/checkin/${encodeURIComponent(token)}/me`),
    retry: false,
    staleTime: 5 * 60_000,
  })

  // Restoring is an effect, not a write during render: React forbids that and
  // warns about it in development.
  const restoredStudent = restored.data?.student
  useEffect(() => {
    if (restoredStudent) {
      setStudent(restoredStudent)
    }
  }, [restoredStudent])

  if (info.isError) {
    return (
      <Shell>
        <div className="mt-10">
          <h1 className="text-xl font-semibold tracking-tight text-ink">โค้ดนี้ใช้ไม่ได้</h1>
          <p lang="th" className="mt-2.5 text-base leading-relaxed text-body">
            {problemInThai(info.error, 'ขอโค้ดใหม่จากครูได้เลย')}
          </p>
        </div>
      </Shell>
    )
  }

  if (info.isPending) {
    return (
      <Shell>
        <Skeleton className="mt-8 h-7 w-48" />
        <Skeleton className="mt-3 h-5 w-64" />
        <Skeleton className="mt-10 h-[52px] w-full rounded-xl" />
        <p lang="th" className="mt-5 text-base text-muted">
          กำลังตรวจโค้ด
        </p>
      </Shell>
    )
  }

  if (!student) {
    return (
      <Shell>
        <p lang="th" className="text-sub font-medium uppercase tracking-wide text-muted">
          เช็คอินเข้าคลาส
        </p>
        <h1 className="mt-2.5 text-xl font-semibold tracking-tight text-ink">{info.data.course_name}</h1>
        <p lang="th" className="mt-1 text-base text-muted">
          {info.data.session_name}
        </p>

        <IdentifyForm
          token={token}
          onIdentified={setStudent}
          error={signInError}
          setError={setSignInError}
        />
      </Shell>
    )
  }

  return (
    <Shell>
      <header className="flex items-center gap-3">
        <Avatar name={student.nickname || student.full_name} />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-xl font-semibold tracking-tight text-ink">
            {student.nickname || student.full_name}
          </h1>
          <p className="num mt-0.5 text-sub text-muted">{student.wcode}</p>
        </div>
        <span className="shrink-0 rounded-full bg-subtle px-3 py-1.5 text-sub font-medium text-ink">
          <span className="num">{formatPoints(student.balance)}</span>{' '}
          <span lang="th">คะแนน</span>
        </span>
      </header>

      <div role="tablist" aria-label="มุมมองของนักเรียน" className="mt-6 flex gap-1 rounded-xl bg-subtle p-1">
        <ViewTab current={view} value="checkin" onSelect={setView}>
          เช็คอิน
        </ViewTab>
        <ViewTab current={view} value="rewards" onSelect={setView}>
          รางวัล
        </ViewTab>
        <ViewTab current={view} value="bag" onSelect={setView}>
          กระเป๋า
        </ViewTab>
      </div>

      {view === 'checkin' ? (
        <CheckInView
          token={token}
          sessionName={info.data.session_name}
          onBalance={(balance) => setStudent((current) => (current ? { ...current, balance } : current))}
        />
      ) : null}
      {view === 'rewards' ? (
        <RewardsView
          token={token}
          balance={student.balance}
          onBalance={(balance) => setStudent((current) => (current ? { ...current, balance } : current))}
        />
      ) : null}
      {view === 'bag' ? (
        <BagView
          token={token}
          onBalance={(balance) => setStudent((current) => (current ? { ...current, balance } : current))}
        />
      ) : null}
    </Shell>
  )
}

// problemInThai maps the server's stable code to the sentence this page shows.
// The server writes one language and it is English, because a code has no
// locale; the student surface is Thai, so it owns its own copy.
function problemInThai(error: unknown, fallback: string): string {
  if (!(error instanceof ProblemError)) {
    return fallback
  }

  switch (error.problem.code) {
    case 'QR_EXPIRED':
      return 'โค้ดหมดอายุแล้ว ขอโค้ดใหม่จากครู'
    case 'QR_CYCLE_EXHAUSTED':
      return 'โค้ดชุดนี้จบแล้ว ขอโค้ดใหม่จากครู'
    case 'SESSION_CLOSED':
      return 'คลาสนี้ปิดแล้ว'
    case 'NOT_ENROLLED':
      return 'คุณไม่ได้ลงทะเบียนในคลาสนี้'
    case 'STUDENT_TERMINATED':
      return 'บัญชีของคุณปิดอยู่ สอบถามที่ออฟฟิศ'
    case 'ACCOUNT_EXPIRED':
      return 'บัญชีนักเรียนหมดอายุ สอบถามที่ออฟฟิศ'
    case 'ALREADY_CHECKED_IN':
      return 'คุณเช็คอินคลาสนี้แล้ว'
    case 'INSUFFICIENT_POINTS':
      return 'คะแนนไม่พอสำหรับรางวัลนี้'
    case 'UNAUTHENTICATED':
      return 'เซสชันหมดอายุ ใส่เลขนักเรียนอีกครั้ง'
    case 'VALIDATION':
      return 'ข้อมูลไม่ถูกต้อง ลองอีกครั้ง'
    default:
      return fallback
  }
}

function Shell({ children }: { children: React.ReactNode }) {
  return <StudentShell>{children}</StudentShell>
}

function ViewTab({
  current,
  value,
  onSelect,
  children,
}: {
  current: View
  value: View
  onSelect: (view: View) => void
  children: React.ReactNode
}) {
  const active = current === value
  return (
    <button
      role="tab"
      type="button"
      aria-selected={active}
      onClick={() => onSelect(value)}
      className={[
        'h-11 flex-1 rounded-lg text-base transition-[background-color,color,box-shadow] duration-140',
        active ? 'bg-surface font-semibold text-ink shadow-[0_1px_2px_rgb(0_0_0/0.08)]' : 'text-muted hover:text-ink',
      ].join(' ')}
    >
      {children}
    </button>
  )
}

// IdentifyForm asks for the number on the first visit, then the device
// remembers it for the life of the session, so a student does not retype it in a
// corridor.
function IdentifyForm({
  token,
  onIdentified,
  error,
  setError,
}: {
  token: string
  onIdentified: (student: StudentIdentity) => void
  error: string | null
  setError: (message: string | null) => void
}) {
  const [wcode, setWcode] = useState('')

  const identify = useMutation({
    mutationFn: () =>
      post<StudentIdentity>(`/checkin/${encodeURIComponent(token)}/identify`, {
        wcode: wcode.trim().toUpperCase(),
      }),
    onSuccess: (data) => {
      setError(null)
      onIdentified(data)
    },
    onError: (err) => {
      setError(problemInThai(err, 'ทำต่อไม่ได้ ขอความช่วยเหลือจากครู'))
    },
  })

  return (
    <form
      className="mt-7 rounded-2xl border border-line bg-surface p-5 shadow-[0_1px_3px_rgb(0_0_0/0.05)]"
      onSubmit={(event) => {
        event.preventDefault()
        identify.mutate()
      }}
    >
      <Field
        id="checkin-wcode"
        label="เลขนักเรียน"
        name="wcode"
        inputMode="text"
        autoCapitalize="characters"
        autoComplete="off"
        spellCheck={false}
        required
        placeholder="W000000"
        value={wcode}
        onChange={(event) => setWcode(event.target.value.toUpperCase())}
        helper="เลขบนบัตรนักเรียน ขึ้นต้นด้วย W"
        left={<UserIcon />}
      />

      {error ? (
        <div className="mt-4">
          <ErrorBanner message={error} />
        </div>
      ) : null}

      <div className="mt-5">
        <PrimaryButton type="submit" disabled={wcode.trim().length < 7} pending={identify.isPending} pendingLabel="กำลังตรวจ">
          <span lang="th">ดำเนินการต่อ</span>
        </PrimaryButton>
      </div>
    </form>
  )
}

// CheckInView is the arrival, the one moment this surface exists for. The number
// carries it: no card, no border, no confetti. Everything else is quiet so the
// points are the only loud thing on the screen.
function CheckInView({
  token,
  sessionName,
  onBalance,
}: {
  token: string
  sessionName: string
  onBalance: (balance: number) => void
}) {
  const [result, setResult] = useState<PublicCheckIn | null>(null)
  const [error, setError] = useState<string | null>(null)
  const queryClient = useQueryClient()

  // The state of this student in this class, which a reload reads. The scan
  // response settles the same state, so the arrival has one source.
  const profile = useQuery({
    queryKey: qk.studentMe(token, ''),
    queryFn: () => api<StudentProfile>(`/checkin/${encodeURIComponent(token)}/me`),
    retry: false,
    staleTime: 0,
  })

  const you = profile.data?.you

  const scan = useMutation({
    mutationFn: () => post<PublicCheckIn>(`/checkin/${encodeURIComponent(token)}/scan`),
    onSuccess: (data) => {
      setError(null)
      setResult(data)
      if (data.points) {
        onBalance(data.points.balance)
      }
      void queryClient.invalidateQueries({ queryKey: qk.studentMe(token, '') })
    },
    onError: (err) => {
      setResult(null)
      setError(problemInThai(err, 'ทำต่อไม่ได้ ลองอีกครั้ง'))
    },
  })

  // The arrival has one source: the state of this student in this class. A scan
  // sets it, a reload reads it, and a duplicate scan says the same thing.
  const checkedIn = result !== null || you?.checked_in === true
  const earned = result?.points?.awarded ?? you?.points_earned ?? 0
  const balance = result?.points?.balance ?? profile.data?.student.balance ?? 0

  // The nearest reward is a plan, not a fact: "อีก 2 คลาส" is something a
  // student can act on, where "อีก 30 คะแนน" is a wall.
  const catalogue = useQuery({
    queryKey: qk.studentRewards(token),
    queryFn: () => api<StudentCatalogue>(`/checkin/${encodeURIComponent(token)}/rewards`),
    enabled: checkedIn,
    staleTime: 60_000,
  })

  if (checkedIn) {
    const nearest = nearestRewardOf(catalogue.data)

    return (
      <div className="mt-9">
        <div className="arrive-fade flex items-center gap-3" style={{ ['--i' as string]: 0 }}>
          <CheckBadge />
          <span lang="th" className="text-base text-muted">
            {result?.already || you?.checked_in ? 'คุณเข้าเรียนแล้ว' : 'เช็คอินแล้ว'}
          </span>
        </div>

        {earned > 0 ? (
          <>
            <div className="arrive-rise mt-5" style={{ ['--i' as string]: 1 }}>
              <p className="num text-[76px] font-semibold leading-none tracking-[-0.04em] text-ink">
                +{earned}
              </p>
              <p lang="th" className="mt-3 text-md font-medium leading-relaxed text-body">
                {sessionName}
              </p>
            </div>

            <div className="arrive-fade mt-7 rounded-2xl border border-line bg-surface px-5 py-4 shadow-[0_1px_3px_rgb(0_0_0/0.04)]" style={{ ['--i' as string]: 2 }}>
              <p lang="th" className="text-sub font-medium text-muted">
                คะแนนที่มี
              </p>
              <p className="num mt-1 text-2xl font-semibold leading-none text-ink">{formatPoints(balance)}</p>
            </div>
          </>
        ) : null}

        {nearest ? (
          <div className="arrive-fade mt-5 rounded-2xl border border-line bg-surface p-4 shadow-[0_1px_3px_rgb(0_0_0/0.04)]" style={{ ['--i' as string]: 3 }}>
            <p lang="th" className="text-sub font-medium text-muted">
              ใกล้ถึงแล้ว
            </p>
            <p lang="th" className="mt-1.5 text-md font-semibold leading-snug text-ink">
              {nearest.name}
            </p>
            <div className="mt-3">
              <ProgressBar value={balance} max={nearest.points} label={nearest.name} />
            </div>
            {nearest.classes_away > 0 ? (
              <p lang="th" className="mt-2.5 text-base font-medium text-blue">
                อีก {nearest.classes_away} คลาส
              </p>
            ) : (
              <p lang="th" className="mt-2.5 text-base font-medium text-blue">
                อีก {formatPoints(nearest.points - balance)} คะแนน
              </p>
            )}
          </div>
        ) : null}

        <style>{`
          .arrive-rise { animation: arrive-rise 240ms cubic-bezier(0.16, 1, 0.3, 1) both; animation-delay: calc(var(--i) * 60ms); }
          .arrive-fade { animation: arrive-fade 200ms ease-out both; animation-delay: calc(var(--i) * 60ms); }
          @keyframes arrive-rise { from { opacity: 0; transform: translateY(10px); } to { opacity: 1; transform: translateY(0); } }
          @keyframes arrive-fade { from { opacity: 0; } to { opacity: 1; } }
          @media (prefers-reduced-motion: reduce) {
            .arrive-rise, .arrive-fade { animation: none; opacity: 1; transform: none; }
          }
        `}</style>
      </div>
    )
  }

  return (
    <div className="mt-8">
      <div className="rounded-2xl border border-line bg-surface p-5 shadow-[0_1px_3px_rgb(0_0_0/0.05)]">
        <p lang="th" className="text-md font-medium text-ink">
          สแกนโค้ดที่ครูเปิดอยู่
        </p>
        <p lang="th" className="mt-1 text-base text-muted">
          {sessionName}
        </p>

        {error ? (
          <div className="mt-4">
            <ErrorBanner message={error} />
          </div>
        ) : null}

        <div className="mt-5">
          <PrimaryButton type="button" onClick={() => scan.mutate()} pending={scan.isPending} pendingLabel="กำลังเช็คอิน">
            <span lang="th">เช็คอิน</span>
          </PrimaryButton>
        </div>
      </div>
    </div>
  )
}

// rewardImage is the reward's slot. An empty url keeps the slot, because a row
// of text with no image is a row a student cannot choose with their eyes.
function rewardImage(url: string | undefined, size: number) {
  return (
    <div
      aria-hidden="true"
      className="shrink-0 overflow-hidden rounded-md border border-line bg-subtle"
      style={{ width: size, height: size }}
    >
      {url ? <img src={url} alt="" className="h-full w-full object-cover" /> : null}
    </div>
  )
}

// nearestRewardOf is the closest reward the student cannot afford yet, within the
// five classes the copy can say without becoming a wall.
function nearestRewardOf(catalogue?: StudentCatalogue): StudentCatalogue['rewards'][number] | null {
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

function RewardsView({
  token,
  balance,
  onBalance,
}: {
  token: string
  balance: number
  onBalance: (balance: number) => void
}) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)
  const [reserved, setReserved] = useState<string | null>(null)

  const catalogue = useQuery({
    queryKey: qk.studentRewards(token),
    queryFn: () => api<StudentCatalogue>(`/checkin/${encodeURIComponent(token)}/rewards`),
  })

  const redeem = useMutation({
    mutationFn: (rewardId: number) =>
      post<{ balance: number }>(`/checkin/${encodeURIComponent(token)}/redeem`, { reward_id: rewardId }),
    onSuccess: (data, rewardId) => {
      const reward = catalogue.data?.rewards.find((rw) => rw.reward_id === rewardId)
      setError(null)
      setReserved(reward?.name ?? null)
      // The spend returns the authoritative balance, so the header agrees
      // without waiting for a reload.
      onBalance(data.balance)
      void queryClient.invalidateQueries({ queryKey: qk.studentRewards(token) })
      void queryClient.invalidateQueries({ queryKey: ['checkin', token, 'me'] })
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
        <button type="button" onClick={() => catalogue.refetch()} className="mt-2 text-sub text-blue">
          ลองอีกครั้ง
        </button>
      </div>
    )
  }

  // The reward you are closest to is the exception, so it takes the full width.
  // The rest are the normal, and they recede.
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
        <p lang="th" className="mt-1 text-sub text-muted">
          รางวัลจะขึ้นที่นี่เมื่อออฟฟิศเพิ่มให้
        </p>
      </div>
    )
  }

  return (
    <div className="mt-6">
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
        <section aria-label="รางวัลที่แลกได้" className="mt-1">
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

function BagView({ token, onBalance }: { token: string; onBalance: (balance: number) => void }) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)

  const profile = useQuery({
    queryKey: qk.studentMe(token, ''),
    queryFn: () => api<StudentProfile>(`/checkin/${encodeURIComponent(token)}/me`),
  })

  const cancel = useMutation({
    mutationFn: (redemptionId: number) =>
      del<{ balance: number }>(`/checkin/${encodeURIComponent(token)}/redemptions/${redemptionId}`),
    onSuccess: (data) => {
      setError(null)
      onBalance(data.balance)
      void queryClient.invalidateQueries({ queryKey: ['checkin', token, 'me'] })
      void queryClient.invalidateQueries({ queryKey: qk.studentRewards(token) })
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
        <button type="button" onClick={() => profile.refetch()} className="mt-2 text-sub text-blue">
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
          <p lang="th" className="mt-1 text-sub text-muted">
            คะแนนที่ได้จะแลกเป็นรางวัลได้ที่นี่
          </p>
        </div>
      ) : null}

      {awaiting.length > 0 ? (
        <>
          <p lang="th" className="text-base font-medium text-ink">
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
          <p lang="th" className="mt-6 text-sub font-medium text-ink">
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

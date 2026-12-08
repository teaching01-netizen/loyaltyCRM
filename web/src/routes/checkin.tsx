import { useEffect, useState } from 'react'
import { useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import { formatPoints } from '../shared/format'
import type {
  CheckInInfo,
  PublicCheckIn,
  StudentCatalogue,
  StudentIdentity,
  StudentProfile,
} from '../shared/api/types'
import { problemInThai } from '../shared/student-copy'
import { BagPanel, nearestRewardOf, RewardsPanel } from '../shared/student-panels'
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
        <RewardsPanel
          base={`/checkin/${encodeURIComponent(token)}`}
          profilePath={`/checkin/${encodeURIComponent(token)}/me`}
          balance={student.balance}
          onBalance={(balance) => setStudent((current) => (current ? { ...current, balance } : current))}
        />
      ) : null}
      {view === 'bag' ? (
        <BagPanel
          base={`/checkin/${encodeURIComponent(token)}`}
          profilePath={`/checkin/${encodeURIComponent(token)}/me`}
          balance={student.balance}
          onBalance={(balance) => setStudent((current) => (current ? { ...current, balance } : current))}
        />
      ) : null}
    </Shell>
  )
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

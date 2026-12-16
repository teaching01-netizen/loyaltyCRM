import { useEffect, useState } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { animate, MotionConfig, motion, useMotionValue, useReducedMotion, useTransform } from 'motion/react'
import { useQueryClient } from '@tanstack/react-query'
import { isStudent401 } from '../shared/api/keys'
import { signOutStudent } from '../shared/api/ops/session'
import { studentDestination, studentIdParam, studentLogin } from '../shared/student-intent'
import { QrScanner } from '../shared/ui/qr-scanner'
import { ProblemError, problemDetail } from '../shared/api/client'
import { formatPoints } from '../shared/format'
import { rewardDistance, studentProblemCopy } from '../shared/student-copy'
import { StudentPocketProvider, useStudentPocket } from '../shared/student-data'
import { PocketGate, RewardsPanel } from '../shared/student-panels'
import {
  Avatar,
  BagIcon,
  BrandMark,
  GiftIcon,
  CheckBadge,
  ErrorBanner,
  StudentNumberField,
  StudentTabs,
  WarwickPoints,
  PrimaryButton,
  ProgressBar,
  QrIcon,
  Skeleton,
  StudentShell,
} from '../shared/ui/student'

type View = 'checkin' | 'rewards' | 'bag'

type NumberDraft = { digits: string; setDigits: (digits: string) => void }

export function CheckInRoute() {
  const token = useParams().token ?? ''
  // Keep only the number draft across an in-page rescan. A new token must
  // never inherit the previous class's confirmation, error or point award.
  const [digits, setDigits] = useState('')
  return (
    <StudentPocketProvider key={token} kind={{ type: 'scan', token }}>
      <CheckInScreen digits={digits} setDigits={setDigits} />
    </StudentPocketProvider>
  )
}

function ScanAgain() {
  const navigate = useNavigate()
  const { token } = useParams()
  const [params] = useSearchParams()
  const session = studentIdParam(params.get('session'))
  const [open, setOpen] = useState(false)
  const [same, setSame] = useState(false)
  return (
    <div className="mt-5">
      <PrimaryButton type="button" onClick={() => setOpen(true)}>
        <QrIcon /> Scan new QR
      </PrimaryButton>
      {same && <p role="alert" className="mt-3 text-secondary">That’s the same code. Ask your teacher to refresh it.</p>}
      <QrScanner open={open} onClose={() => setOpen(false)} onScanned={next => {
        setOpen(false)
        if (next === token) setSame(true)
        else navigate('/checkin/' + encodeURIComponent(next) + (session ? '?session=' + session : ''), { replace: true })
      }} />
    </div>
  )
}

function CheckInScreen({ digits, setDigits }: NumberDraft) {
  const pocket = useStudentPocket()
  const { info, student, failureCode, you, checkedIn, restoring } = pocket.scan
  const [params] = useSearchParams()
  const expected = studentIdParam(params.get('session'))
  const requested = params.get('view')
  const spending = requested === 'bag' || requested === 'rewards'
  const reward = studentIdParam(params.get('reward'))
  const login = studentLogin(requested ?? '', reward)
  const back = <Link to="/" className="student-secondary">Back to start</Link>
  if (expected && you && expected !== you.session_id) return (
    <Shell brand>
      <h1 className="text-xl">Different class</h1>
      <p role="alert" className="mt-3">This code is for {you.course_name} · {you.session_name}. Scan the code for the class you selected.</p>
      <ScanAgain />
      {back}
    </Shell>
  )

  if (spending) {
    if (isStudent401(pocket.bag.error) || isStudent401(pocket.catalogue.error)) {
      return <Navigate to={login} state={{ studentExpired: true }} replace />
    }
    if (pocket.fullLogin) {
      const target = studentDestination(new URLSearchParams({ next: requested, reward: String(reward) }))
      return <Navigate replace to={target} />
    }
  }

  // A closed/rotated QR can still name a confirmed receipt. Never replace
  // that receipt with an error when the display-only read resolves it.
  if (student && checkedIn && (you || info.data) && !isStudent401(pocket.bag.error)) {
    return <StudentWorkspace clearDraft={() => setDigits('')} courseName={you?.course_name ?? info.data!.course_name} sessionName={you?.session_name ?? info.data!.session_name} />
  }
  const code = info.error instanceof ProblemError ? info.error.code : failureCode ?? you?.scan_reason
  const closed = code === 'SESSION_CLOSED'
  const needsNewCode = ['QR_EXPIRED', 'QR_CYCLE_EXHAUSTED', 'INVALID_TOKEN'].includes(code ?? '')
  if ((closed || needsNewCode) && !restoring) {
    const message = info.isError ? studentProblemCopy(info.error, 'Ask your teacher for a new code') :
      pocket.scan.identifyError ?? pocket.scan.checkInError ?? 'Ask your teacher about attendance.'
    return (
      <Shell brand>
        <h1 className="mt-6 text-2xl">{closed ? 'Class closed' : 'This code doesn’t work'}</h1>
        <p className="mt-3 text-md text-secondary">{message}</p>
        <ScanAgain />
        {spending && <Link className="student-secondary" to={login}>Continue to {requested}</Link>}
        <Link to="/" className="student-secondary">Back to start</Link>
      </Shell>
    )
  }

  if (info.isError && !restoring) {
    return (
      <Shell brand>
        <div className="mt-10">
          <h1 className="text-xl font-semibold tracking-tight text-ink">Couldn’t check this code</h1>
          <p className="mt-2.5 text-base leading-relaxed text-body">
            {studentProblemCopy(info.error, problemDetail(info.error, 'Check your connection and try again.'))}
          </p>
          <div className="mt-6">
            <PrimaryButton type="button" onClick={() => void info.refetch()}>
              <span>Try again</span>
            </PrimaryButton>
            <Link
              to="/"
              className="mt-3 flex h-pocket-control items-center justify-center rounded-xl border border-line bg-surface text-base font-medium text-ink transition-colors duration-140 hover:border-muted"
            >
              Back to start
            </Link>
          </div>
        </div>
      </Shell>
    )
  }

  if (!info.data || restoring) {
    return (
      <Shell brand>
        <Skeleton className="mt-8 h-7 w-48" />
        <Skeleton className="mt-3 h-5 w-64" />
        <Skeleton className="mt-10 h-pocket-control w-full rounded-xl" />
        <p role="status" className="mt-5 text-base text-secondary">
          Checking code and student sign-in…
        </p>
        {back}
      </Shell>
    )
  }

  const refusedAccount = pocket.bag.error instanceof ProblemError &&
    ['ACCOUNT_EXPIRED', 'STUDENT_TERMINATED'].includes(pocket.bag.error.code)
  if (pocket.bag.isError && !isStudent401(pocket.bag.error)) return (
    <Shell brand>
      <h1 className="text-xl">{info.data.course_name} · {info.data.session_name}</h1>
      <ErrorBanner message={studentProblemCopy(pocket.bag.error, 'Couldn’t check your student session. Check your connection and try again.')} />
      {refusedAccount ? (
        <PrimaryButton type="button" onClick={() => { setDigits(''); pocket.scan.reset() }}>
          Use another student number
        </PrimaryButton>
      ) : (
        <button className="student-secondary" onClick={() => void pocket.bag.refetch()}>Try again</button>
      )}
      {back}
    </Shell>
  )

  if (student && (isStudent401(pocket.bag.error) || isStudent401(pocket.catalogue.error) || failureCode === 'UNAUTHENTICATED' || failureCode === 'FORBIDDEN' || failureCode === 'CONFLICT')) return (
    <Shell brand>
      <h1 className="text-xl">{info.data.course_name} · {info.data.session_name}</h1>
      <ErrorBanner message="Your session ended or changed. Verify your number before checking attendance." />
      <PrimaryButton type="button" onClick={pocket.scan.reset}>Enter student number again</PrimaryButton>
      {back}
    </Shell>
  )

  if (student && !you) return (
    <Shell brand>
      <h1 className="text-xl">Couldn’t verify this class</h1>
      <p>Check with your teacher or scan the current QR code.</p>
      <button className="student-secondary" onClick={() => { void info.refetch(); void pocket.bag.refetch() }}>Try again</button>
      <ScanAgain />
      {back}
    </Shell>
  )

  if (!student) {
    return (
      <Shell brand>
        <p className="text-base font-medium text-secondary">
          Check in to class
        </p>
        <h1 className="mt-2.5 text-xl font-semibold tracking-tight text-ink">{info.data.course_name}</h1>
        <p className="mt-1 text-base text-secondary">
          {info.data.session_name}
        </p>

        <p className="mt-3 text-secondary">No phone or sign-in needed. Check your name and points before you confirm.</p>
        <IdentifyForm digits={digits} setDigits={setDigits} />
        {back}
      </Shell>
    )
  }

  return <StudentWorkspace clearDraft={() => setDigits('')} courseName={info.data.course_name} sessionName={info.data.session_name} />
}

function Shell({ children, brand = false }: { children: React.ReactNode; brand?: boolean }) {
  return (
    <StudentShell>
      {brand ? (
        <div className="mb-9 pt-1">
          <BrandMark />
        </div>
      ) : null}
      {children}
    </StudentShell>
  )
}

// The class remains one tap away while a scan-only student browses.
type ClassInfo = { courseName: string; sessionName: string }

function StudentWorkspace({ courseName, sessionName, clearDraft }: ClassInfo & { clearDraft: () => void }) {
  const client = useQueryClient()
  const [switching, setSwitching] = useState(false)
  const [switchError, setSwitchError] = useState(false)
  async function changeStudent() {
    setSwitching(true)
    setSwitchError(false)
    try {
      await signOutStudent(client)
      clearDraft()
      selectView('checkin')
      setSwitching(false)
    } catch {
      setSwitchError(true)
      setSwitching(false)
    }
  }
  const pocket = useStudentPocket()
  const student = pocket.scan.student
  const balance = pocket.balance
  const [searchParams, setSearchParams] = useSearchParams()
  const viewParam = searchParams.get('view')
  const done = pocket.scan.checkedIn
  const blocked = pocket.scan.you?.scan_reason === 'NOT_ENROLLED' ||
    ['LIMIT_REACHED', 'ALREADY_AWARDED', 'NOT_ENROLLED', 'STUDENT_TERMINATED', 'ACCOUNT_EXPIRED'].includes(pocket.scan.failureCode ?? '')
  const view: View = viewParam === 'rewards' || viewParam === 'bag' ? viewParam : 'checkin'
  if (!student) return null

  function selectView(next: View) {
    const params = new URLSearchParams(searchParams)
    params.delete('reward')
    if (next === 'checkin') params.delete('view')
    else params.set('view', next)
    setSearchParams(params, { replace: true })
  }
  const instruction = done ? 'Attendance recorded'
    : blocked ? 'Check-in unavailable · Change student or ask your teacher'
    : view === 'checkin' ? 'Check the name before you confirm' : 'Check-in pending · Return to Classes to confirm'
  const awaiting = (pocket.bag.data?.bag ?? []).filter((row) => row.status === 'awaiting').length;
  const canRedeem = (pocket.catalogue.data?.rewards ?? []).some(
    (rw) => !rw.redeemed && rw.points <= balance,
  );

  return (
    <MotionConfig reducedMotion="user">
      <StudentShell
        tabs
        footer={pocket.fullLogin ? <StudentTabs bagCount={awaiting} rewardsAccent={canRedeem || pocket.nearestReward !== null} /> : (
          <ScanTabBar
            current={view}
            onSelect={selectView}
            bagCount={awaiting}
            rewardsAccent={canRedeem || pocket.nearestReward !== null}
          />
        )}
      >
        {pocket.sessionChanged && <ErrorBanner message="This device changed student sessions. Check the name and student number again." />}
        <p className="mb-4 text-base font-medium text-secondary">
          {pocket.fullLogin ? 'Signed in' : 'Class check-in'} · {instruction}
        </p>
        <header className="flex flex-wrap items-center gap-3">
          <Avatar name={student.nickname || student.full_name} />
          <div className="min-w-0 flex-[1_1_8rem]">
            <h1 className="text-xl font-semibold tracking-tight text-ink">
              {student.nickname || student.full_name}
            </h1>
            <p className="mt-0.5 whitespace-nowrap font-mono text-sub text-secondary">{student.wcode}</p>
          </div>
          <WarwickPoints value={balance} />
        </header>

        <button type="button" disabled={switching || pocket.scan.checkInPending} onClick={changeStudent}
          className="mt-1 flex min-h-touch items-center self-start text-sub font-medium text-tealdeep">
          {switching ? 'Signing out…' : pocket.fullLogin ? 'Not you? Sign out' : 'Not you? Change student'}
        </button>
        {switchError && <ErrorBanner message="Couldn’t sign out. Check your connection and try again." />}
        {view === 'checkin' && !switching && (
          <CheckInView blocked={blocked} courseName={courseName} sessionName={sessionName} onExplore={() => selectView('rewards')} />
        )}
        {!done && view === 'checkin' && <Link to="/" className="student-secondary">Back to start</Link>}
        {view === 'rewards' && <h2 className="text-xl">Rewards</h2>}
        {view === 'rewards' ? (
          <PocketGate needs={['catalogue']} loading="Loading rewards" failed="Rewards couldn't load">
            <RewardsPanel />
          </PocketGate>
        ) : null}
        {view === 'bag' && !pocket.fullLogin && (
          <div className="mt-6">
            <h2 className="text-xl">Your bag</h2>
            <p className="mt-2 text-secondary">Check-in only needs your student number. Sign in with the six digits after W and your registered phone to protect your points and manage rewards.</p>
            <Link className="student-secondary" to={studentLogin('bag')}>Sign in to view bag</Link>
          </div>
        )}
      </StudentShell>
    </MotionConfig>
  );
}

// ScanTabBar is the scan pocket's bottom bar \u2014 the same chrome, in the
// same place, as the signed-in pocket's StudentTabs, so a student who
// arrived by QR and one who signed in at home meet the same navigation.
// It stays button-based (the three views swap in place over one URL, the
// token) with the view mirrored into ?view= so a reload or a shared link
// keeps the student's place. Badges mirror the signed-in bar: a count on
// Bag while anything awaits pickup, a dot on Rewards when something is
// redeemable now or nearly there.
function ScanTabBar({
  current,
  onSelect,
  bagCount,
  rewardsAccent,
}: {
  current: View;
  onSelect: (view: View) => void;
  bagCount: number;
  rewardsAccent: boolean;
}) {
  return (
    <nav
      aria-label="Student menu"
      className="student-tabs sticky bottom-0 z-tabs mt-auto"
    >
      <ul className="flex items-stretch">
        <ScanTab current={current} value="checkin" onSelect={onSelect} label="Classes" icon={<QrIcon />} />
        <ScanTab
          current={current}
          value="rewards"
          onSelect={onSelect}
          label="Rewards"
          icon={<GiftIcon />}
          badge={rewardsAccent ? 'dot' : undefined}
        />
        <ScanTab
          current={current}
          value="bag"
          onSelect={onSelect}
          label="Bag"
          icon={<BagIcon />}
          badge={bagCount > 0 ? bagCount : undefined}
        />
      </ul>
    </nav>
  );
}

function ScanTab({
  current,
  value,
  onSelect,
  label,
  icon,
  badge,
}: {
  current: View;
  value: View;
  onSelect: (view: View) => void;
  label: string;
  icon: React.ReactNode;
  badge?: number | 'dot';
}) {
  const active = current === value;
  const a11yLabel =
    label + ' view' + (typeof badge === 'number' ? ', ' + badge + ' awaiting pickup' : '');
  return (
    <li className="flex-1">
      <button
        type="button"
        aria-label={a11yLabel}
        aria-pressed={active}
        onClick={() => onSelect(value)}
        className={
          'student-tab relative flex w-full flex-col items-center justify-center gap-0.5 rounded-full transition-colors duration-140 ' +
          (active ? 'font-medium text-tealdeep' : 'text-secondary hover:text-body')
        }
      >
        {active ? (
          <motion.span
            layoutId="checkin-view-tab"
            aria-hidden="true"
            className="student-selection absolute inset-0 rounded-full"
            transition={{ type: 'spring', stiffness: 420, damping: 36 }}
          />
        ) : null}
        <span aria-hidden="true" className="relative">
          {icon}
          {badge === 'dot' ? (
            <span className="absolute -right-1.5 -top-0.5 h-2 w-2 rounded-full bg-tealdeep" />
          ) : typeof badge === 'number' ? (
            <span className="absolute -right-2.5 -top-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-tealdeep px-1 text-xs font-semibold leading-none text-surface">
              {badge}
            </span>
          ) : null}
        </span>
        <span className="relative">{label}</span>
      </button>
    </li>
  );
}

// IdentifyForm asks for the number on the first visit, then the device
// remembers it for the life of the session, so a student does not retype it in a
// corridor.
function IdentifyForm({ digits, setDigits }: NumberDraft) {
  const pocket = useStudentPocket()
  const ready = /^[0-9]{6}$/.test(digits)
  const error = pocket.scan.identifyError

  return (
    <form
      className="mt-7 rounded-2xl border border-line bg-surface p-5 shadow-card"
      onSubmit={(event) => {
        event.preventDefault()
        if (ready && !pocket.scan.identifyPending) pocket.scan.identify('W' + digits)
      }}
    >
      <StudentNumberField id="checkin-wcode" digits={digits} onDigits={setDigits} />

      {error ? (
        <div className="mt-4">
          <ErrorBanner message={error} />
        </div>
      ) : null}

      <div className="mt-5">
        <PrimaryButton type="submit" disabled={!ready} pending={pocket.scan.identifyPending} pendingLabel="Checking…">
          <span>Continue</span>
        </PrimaryButton>
      </div>
      <details className="mt-3 text-sub text-secondary">
        <summary className="min-h-touch cursor-pointer py-3">Forgot your student number?</summary>
        Check your Warwick student card or ask your teacher for help.
      </details>
    </form>
  )
}

const arriveContainer = {
  hidden: {},
  show: { transition: { staggerChildren: 0.06 } },
}

const arriveItem = {
  hidden: { opacity: 0, y: 10 },
  show: { opacity: 1, y: 0, transition: { duration: 0.24, ease: [0.16, 1, 0.3, 1] as const } },
}

// CountUp is the arrival's one loud number, counted. Under reduced motion it
// simply is the final value — the state never depends on the animation.
function CountUp({ value }: { value: number }) {
  const reduce = useReducedMotion()
  const mv = useMotionValue(0)
  const text = useTransform(mv, (v) => `+${Math.round(v)}`)

  useEffect(() => {
    if (reduce) {
      mv.set(value)
      return
    }
    const controls = animate(mv, value, { duration: 0.45, ease: 'easeOut' })
    return () => controls.stop()
  }, [value, reduce, mv])

  return <motion.span>{text}</motion.span>
}

// CheckInView is the arrival, the one moment this surface exists for. The number
// carries it: no card, no border, no confetti. Everything else is quiet so the
// points are the only loud thing on the screen. The scan stays pessimistic:
// the arrival shows server truth only, never an optimistic promise.
function PointsWelcome({ studentId }: { studentId: string }) {
  const key = 'warwick.pointsWelcome.' + studentId
  const [visible, setVisible] = useState(() => {
    try { return !localStorage.getItem(key) } catch { return true }
  })
  useEffect(() => {
    try { localStorage.setItem(key, 'seen') } catch { /* Optional device preference. */ }
  }, [key])
  if (!visible) return null
  return (
    <aside className="points-welcome">
      <h3 className="text-lg">Welcome to Warwick Points</h3>
      <p className="mt-2 text-secondary">Earn points in class. To redeem a reward, protect your points by signing in with the six digits after W and your registered phone.</p>
      <div className="mt-3 flex flex-wrap items-center gap-x-6">
        <Link className="inline-flex min-h-touch items-center font-semibold text-tealdeep" to={studentLogin('rewards')}>Sign in for rewards</Link>
        <button type="button" className="min-h-touch text-secondary" onClick={() => setVisible(false)}>Not now</button>
      </div>
    </aside>
  )
}

function CheckInView({ courseName, sessionName, blocked, onExplore }: ClassInfo & { blocked: boolean; onExplore: () => void }) {
  const pocket = useStudentPocket()
  const scan = pocket.scan
  const error = scan.checkInError

  // The arrival has one source: the state of this student in this class. A scan
  // sets it, a reload reads it, and a duplicate scan says the same thing.
  const checkedIn = scan.checkedIn
  const earned = scan.earned
  const balance = pocket.balance

  // The nearest reward is a plan, not a fact: "2 more classes" is something a
  // student can act on, where "30 more points" is a wall.
  if (checkedIn) {
    const nearest = pocket.nearestReward

    return (
      <motion.div className="mt-4" variants={arriveContainer} initial="hidden" animate="show">
        <motion.div variants={arriveItem} className="flex flex-col items-center text-center" role="status">
          <CheckBadge size={56} />
          <h2 className="mt-4 text-xl text-ink">
            {scan.already ? "You're checked in" : 'Checked in'}
          </h2>
          <p className="mt-2 text-md font-medium text-body">{courseName}</p>
          {sessionName && sessionName !== courseName && <p className="mt-1 text-base text-secondary">{sessionName}</p>}
          {earned > 0 && <span className="sr-only">{formatPoints(earned)} points earned</span>}
          <p className="mt-3 text-sub text-secondary">
            {scan.already ? 'Already recorded. No need to scan again.' : 'Check-in complete.'}
            {earned === 0 && (scan.already ? ' No points recorded for this class.' : ' No new points for this check-in.')}
            {earned === 0 && ' Ask your teacher if you expected points.'}
          </p>
        </motion.div>

        {earned > 0 && (
          <motion.div aria-hidden="true" variants={arriveItem} className="my-8 text-center">
            <p className="text-moment font-semibold leading-none tracking-tight text-tealdeep tabular-nums">
              {scan.already ? formatPoints(earned) : <CountUp value={earned} />}
            </p>
            <p className="mt-2 text-base font-medium text-secondary">{scan.already ? 'Points for this class' : 'Points earned'}</p>
          </motion.div>
        )}

        {pocket.catalogue.isError && (
          <div role="alert">
            <p>Attendance is recorded. Couldn’t check your rewards.</p>
            <button className="student-secondary w-full" onClick={() => void pocket.catalogue.refetch()}>Try again</button>
          </div>
        )}
        {nearest ? (
          <motion.div variants={arriveItem} className="mt-5 rounded-2xl border border-line bg-surface p-4 shadow-card">
            <p className="text-sub font-medium text-secondary">
              Next reward · {formatPoints(nearest.points)} points
            </p>
            <p className="mt-1.5 text-md font-semibold leading-snug text-ink">
              {nearest.name}
            </p>
            <div className="mt-3">
              <ProgressBar value={balance} max={nearest.points} label={nearest.name} />
            </div>
            <p className="mt-2.5 text-base font-medium text-tealdeep">
              {rewardDistance(nearest.points - balance, pocket.perClassPoints)}
            </p>
          </motion.div>
        ) : null}
        {pocket.fullLogin ? (
          <Link className="student-secondary" to="/student/rewards">Explore rewards</Link>
        ) : (
          <button type="button" className="student-secondary w-full" onClick={onExplore}>Explore rewards</button>
        )}
        <Link className="student-secondary" to={pocket.fullLogin ? '/student' : '/'}>{pocket.fullLogin ? 'Back to classes' : 'Back to start'}</Link>
        {!pocket.fullLogin && pocket.bag.isSuccess && scan.student && (
          <PointsWelcome studentId={scan.student.student_id} />
        )}
      </motion.div>
    )
  }

  const reason = scan.you?.scan_reason
  const points = scan.you?.scan_points
  return (
    <div className="mt-4">
      <div className="rounded-2xl border border-line bg-surface p-5 shadow-card">
        <h2 className="text-xl text-ink">{courseName}</h2>
        {sessionName && sessionName !== courseName && <p className="mt-1 text-base text-secondary">{sessionName}</p>}

        {error ? (
          <div className="mt-4">
            <ErrorBanner message={error} />
          </div>
        ) : null}

        {reason === 'NOT_ENROLLED' && <ErrorBanner message="This student is not enrolled in this class. Change student or ask your teacher." />}
        {blocked ? <ScanAgain /> : (
          <div className="mt-5">
            <p className="mb-3 text-base">
              {points === undefined ? 'Attendance only confirmed after your tap. Points depend on class limits.'
                : points > 0 ? `Eligible for ${formatPoints(points)} points for this check-in.`
                : 'Attendance only · 0 new points.'}
              {reason === 'LIMIT_REACHED' && ' Class points limit reached.'}
              {reason === 'ALREADY_AWARDED' && ' Points already awarded.'}
            </p>
            <PrimaryButton type="button" onClick={() => scan.checkIn()} pending={scan.checkInPending} pendingLabel="Checking in…">
              <span>Confirm check-in</span>
            </PrimaryButton>
          </div>
        )}
      </div>
    </div>
  )
}
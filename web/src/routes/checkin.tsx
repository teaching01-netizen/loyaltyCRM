import { useEffect, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { animate, MotionConfig, motion, useMotionValue, useReducedMotion, useTransform } from 'motion/react'
import { problemDetail } from '../shared/api/client'
import { formatPoints } from '../shared/format'
import { studentProblemCopy } from '../shared/student-copy'
import { StudentPocketProvider, useStudentPocket } from '../shared/student-data'
import { BagPanel, PocketGate, RewardsPanel } from '../shared/student-panels'
import {
  Avatar,
  BagIcon,
  BrandMark,
  GiftIcon,
  CheckBadge,
  ErrorBanner,
  Field,
  PointsPill,
  PrimaryButton,
  ProgressBar,
  QrIcon,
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
  return (
    <StudentPocketProvider kind={{ type: 'scan', token }}>
      <CheckInScreen />
    </StudentPocketProvider>
  )
}

function CheckInScreen() {
  const pocket = useStudentPocket()
  const { info, student } = pocket.scan

  if (info.isError) {
    return (
      <Shell brand>
        <div className="mt-10">
          <h1 className="text-xl font-semibold tracking-tight text-ink">This code doesn't work</h1>
          <p className="mt-2.5 text-base leading-relaxed text-body">
            {studentProblemCopy(info.error, problemDetail(info.error, 'Ask your teacher for a new code'))}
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

  if (info.isPending) {
    return (
      <Shell brand>
        <Skeleton className="mt-8 h-7 w-48" />
        <Skeleton className="mt-3 h-5 w-64" />
        <Skeleton className="mt-10 h-pocket-control w-full rounded-xl" />
        <p className="mt-5 text-base text-secondary">
          Checking code…
        </p>
      </Shell>
    )
  }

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

        <IdentifyForm />
      </Shell>
    )
  }

  return <StudentWorkspace sessionName={info.data.session_name} />
}

function Shell({ children, brand = false }: { children: React.ReactNode; brand?: boolean }) {
  return (
    <StudentShell>
      {brand ? (
        <div className="pt-1">
          <BrandMark />
        </div>
      ) : null}
      {children}
    </StudentShell>
  )
}

// StudentWorkspace mounts only after identity is proven (restore or
// identify), which is also what enables the provider's catalogue/bag
// queries — they never fire anonymously before the session exists.
function StudentWorkspace({ sessionName }: { sessionName: string }) {
  const pocket = useStudentPocket()
  const student = pocket.scan.student
  const balance = pocket.balance
  const [searchParams, setSearchParams] = useSearchParams();
  const viewParam = searchParams.get('view');
  const view: View = viewParam === 'rewards' || viewParam === 'bag' ? viewParam : 'checkin';
  if (!student) return null;

  const selectView = (next: View) =>
    setSearchParams(next === 'checkin' ? {} : { view: next }, { replace: true });
  const awaiting = (pocket.bag.data?.bag ?? []).filter((row) => row.status === 'awaiting').length;
  const canRedeem = (pocket.catalogue.data?.rewards ?? []).some(
    (rw) => !rw.redeemed && rw.points <= balance,
  );

  return (
    <MotionConfig reducedMotion="user">
      <StudentShell
        tabs
        footer={
          <ScanTabBar
            current={view}
            onSelect={selectView}
            bagCount={awaiting}
            rewardsAccent={canRedeem || pocket.nearestReward !== null}
          />
        }
      >
        <header className="flex items-center gap-3">
          <Avatar name={student.nickname || student.full_name} />
          <div className="min-w-0 flex-1">
            <h1 className="truncate text-xl font-semibold tracking-tight text-ink">
              {student.nickname || student.full_name}
            </h1>
            <p className="num mt-0.5 text-sub text-secondary">{student.wcode}</p>
          </div>
          <PointsPill value={balance} />
        </header>

        {view === 'checkin' ? <CheckInView sessionName={sessionName} /> : null}
        {view === 'rewards' ? (
          <PocketGate needs={['catalogue']} loading="Loading rewards" failed="Rewards couldn't load">
            <RewardsPanel />
          </PocketGate>
        ) : null}
        {view === 'bag' ? (
          <PocketGate needs={['bag']} loading="Loading bag" failed="Bag couldn't load">
            <BagPanel />
          </PocketGate>
        ) : null}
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
      className="sticky bottom-0 z-tabs -mx-5 mt-auto border-t border-line bg-canvas px-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-1.5 shadow-tabbar"
    >
      <ul className="flex items-stretch">
        <ScanTab current={current} value="checkin" onSelect={onSelect} label="Check in" icon={<QrIcon />} />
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
          'relative flex h-12 w-full flex-col items-center justify-center gap-0.5 rounded-lg text-sub transition-colors duration-140 ' +
          (active ? 'font-medium text-ink' : 'text-secondary hover:text-body')
        }
      >
        {active ? (
          <motion.span
            layoutId="checkin-view-tab"
            aria-hidden="true"
            className="absolute inset-0 rounded-lg bg-subtle"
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
function IdentifyForm() {
  const pocket = useStudentPocket()
  const [wcode, setWcode] = useState('')
  const error = pocket.scan.identifyError

  return (
    <form
      className="mt-7 rounded-2xl border border-line bg-surface p-5 shadow-card"
      onSubmit={(event) => {
        event.preventDefault()
        pocket.scan.identify(wcode)
      }}
    >
      <Field
        id="checkin-wcode"
        label="Student number"
        name="wcode"
        inputMode="text"
        autoCapitalize="characters"
        autoComplete="off"
        spellCheck={false}
        required
        placeholder="W000000"
        value={wcode}
        onChange={(event) => setWcode(event.target.value.toUpperCase())}
        helper="The number on your student card, starting with W"
        left={<UserIcon />}
      />

      {error ? (
        <div className="mt-4">
          <ErrorBanner message={error} />
        </div>
      ) : null}

      <div className="mt-5">
        <PrimaryButton type="submit" disabled={wcode.trim().length < 7} pending={pocket.scan.identifyPending} pendingLabel="Checking…">
          <span>Continue</span>
        </PrimaryButton>
      </div>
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
function CheckInView({ sessionName }: { sessionName: string }) {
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
      <motion.div className="mt-9" variants={arriveContainer} initial="hidden" animate="show">
        <motion.div variants={arriveItem} className="flex items-center gap-3">
          <CheckBadge />
          <span className="text-base text-secondary">
            {scan.already ? "You're checked in" : 'Checked in'}
          </span>
        </motion.div>

        {earned > 0 ? (
          <>
            <motion.div variants={arriveItem} className="mt-5">
              <p className="num text-moment font-semibold leading-none tracking-[-0.04em] text-ink">
                <CountUp value={earned} />
              </p>
              <p className="mt-3 text-md font-medium leading-relaxed text-body">
                {sessionName}
              </p>
            </motion.div>

            <motion.div variants={arriveItem} className="mt-7 rounded-2xl border border-line bg-surface px-5 py-4 shadow-card">
              <p className="text-sub font-medium text-secondary">
                Your points
              </p>
              <p className="num mt-1 text-2xl font-semibold leading-none text-ink">{formatPoints(balance)}</p>
            </motion.div>
          </>
        ) : null}

        {nearest ? (
          <motion.div variants={arriveItem} className="mt-5 rounded-2xl border border-line bg-surface p-4 shadow-card">
            <p className="text-sub font-medium text-secondary">
              Almost there
            </p>
            <p className="mt-1.5 text-md font-semibold leading-snug text-ink">
              {nearest.name}
            </p>
            <div className="mt-3">
              <ProgressBar value={balance} max={nearest.points} label={nearest.name} />
            </div>
            <p className="mt-2.5 text-base font-medium text-tealdeep">
              {formatPoints(nearest.points - balance)} more points
            </p>
          </motion.div>
        ) : null}
      </motion.div>
    )
  }

  return (
    <div className="mt-8">
      <div className="rounded-2xl border border-line bg-surface p-5 shadow-card">
        <p className="text-md font-medium text-ink">
          Scan the code your teacher has open
        </p>
        <p className="mt-1 text-base text-secondary">
          {sessionName}
        </p>

        {error ? (
          <div className="mt-4">
            <ErrorBanner message={error} />
          </div>
        ) : null}

        <div className="mt-5">
          <PrimaryButton type="button" onClick={() => scan.checkIn()} pending={scan.checkInPending} pendingLabel="Checking in…">
            <span>Check in</span>
          </PrimaryButton>
        </div>
      </div>
    </div>
  )
}
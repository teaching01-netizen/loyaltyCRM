import { lazy, Suspense, useState, type ReactNode } from 'react'
import { createBrowserRouter, Outlet, ScrollRestoration, useLocation, useNavigate } from 'react-router-dom'
import { Link } from 'react-router-dom'
import { Button } from '../shared/ui/button'
import { BalanceNumber, CameraIcon, Skeleton, StudentShell, StudentTabs, WarwickMark } from '../shared/ui/student'
import { StudentPocketProvider, useStudentPocket } from '../shared/student-data'
import { AppShell } from './shell'

// Every route page is a lazy chunk. The student pocket must not download
// the staff admin surfaces (or the reverse) to render its first screen:
// each page loads its own code on navigation, and shared chrome (shells,
// tab bar) stays in the entry chunk. Heavy libraries follow the same rule
// inside their pages -- e.g. the QR decoder loads only when a camera opens.

// Stale-deploy recovery for lazy chunks. A tab opened before a deploy
// holds old chunk hashes; hashed assets are immutable, so its next
// navigation asks for a file the new bundle no longer has and the import
// rejects. Reloading once picks up the new index and entry -- the normal
// case resolves invisibly. The timestamp guard keeps a genuinely broken
// chunk from reload-looping: a second failure within 30s falls through
// to the route's error screen instead.
function recoverable<T>(load: () => Promise<T>): Promise<T> {
  return load().catch((error: unknown) => {
    let last = 0
    try {
      last = Number(sessionStorage.getItem('chunk-reload-at') ?? 0)
      if (Date.now() - last > 30_000) {
        sessionStorage.setItem('chunk-reload-at', String(Date.now()))
      }
    } catch {
      // Storage unavailable (private mode): fall through to the error screen.
    }
    if (last === 0 || Date.now() - last > 30_000) {
      window.location.reload()
      // The reload replaces this page; stay pending so Suspense keeps the
      // fallback until it arrives.
      return new Promise<T>(() => {})
    }
    throw error
  })
}

const LoginRoute = lazy(() => recoverable(() => import('../routes/login').then((m) => ({ default: m.LoginRoute }))))
const CoursesRoute = lazy(() => recoverable(() => import('../routes/courses').then((m) => ({ default: m.CoursesRoute }))))
const CourseClassesRoute = lazy(() => recoverable(() => import('../routes/course-classes').then((m) => ({ default: m.CourseClassesRoute }))))
const RoomRoute = lazy(() => recoverable(() => import('../routes/room').then((m) => ({ default: m.RoomRoute }))))
const AdminAuditRoute = lazy(() => recoverable(() => import('../routes/admin-audit').then((m) => ({ default: m.AdminAuditRoute }))))
const AdminRolesRoute = lazy(() => recoverable(() => import('../routes/admin-roles').then((m) => ({ default: m.AdminRolesRoute }))))
const AccountRoute = lazy(() => recoverable(() => import('../routes/account').then((m) => ({ default: m.AccountRoute }))))
const LandingRoute = lazy(() => recoverable(() => import('../routes/landing').then((m) => ({ default: m.LandingRoute }))))
const StudentLoginRoute = lazy(() => recoverable(() => import('../routes/student-login').then((m) => ({ default: m.StudentLoginRoute }))))
const StudentHomeRoute = lazy(() => recoverable(() => import('../routes/student-home').then((m) => ({ default: m.StudentHomeRoute }))))
const StudentRewardsRoute = lazy(() => recoverable(() => import('../routes/student-rewards').then((m) => ({ default: m.StudentRewardsRoute }))))
const StudentBagRoute = lazy(() => recoverable(() => import('../routes/student-bag').then((m) => ({ default: m.StudentBagRoute }))))
const StudentCourseRoute = lazy(() => recoverable(() => import('../routes/student-course').then((m) => ({ default: m.StudentCourseRoute }))))
const RewardsRoute = lazy(() => recoverable(() => import('../routes/rewards').then((m) => ({ default: m.RewardsRoute }))))
const RedemptionsRoute = lazy(() => recoverable(() => import('../routes/redemptions').then((m) => ({ default: m.RedemptionsRoute }))))
const AdminCoursesRoute = lazy(() => recoverable(() => import('../routes/admin-courses').then((m) => ({ default: m.AdminCoursesRoute }))))
const EnrolRoute = lazy(() => recoverable(() => import('../routes/admin-courses').then((m) => ({ default: m.EnrolRoute }))))
const AdminCampaignsRoute = lazy(() => recoverable(() => import('../routes/admin-campaigns').then((m) => ({ default: m.AdminCampaignsRoute }))))
const AdminStudentsRoute = lazy(() => recoverable(() => import('../routes/admin-students').then((m) => ({ default: m.AdminStudentsRoute }))))
const AdminStaffRoute = lazy(() => recoverable(() => import('../routes/admin-staff').then((m) => ({ default: m.AdminStaffRoute }))))
const AdminMigrationRoute = lazy(() => recoverable(() => import('../routes/admin-migration').then((m) => ({ default: m.AdminMigrationRoute }))))
const AbsencesRoute = lazy(() => recoverable(() => import('../routes/absences').then((m) => ({ default: m.AbsencesRoute }))))
const LedgerRoute = lazy(() => recoverable(() => import('../routes/ledger').then((m) => ({ default: m.LedgerRoute }))))
const PointsRoute = lazy(() => recoverable(() => import('../routes/points').then((m) => ({ default: m.PointsRoute }))))
const CheckInRoute = lazy(() => recoverable(() => import('../routes/checkin').then((m) => ({ default: m.CheckInRoute }))))

// One quiet fallback for a chunk on its way. Per-route boundary, so the
// shell and tab bar around it stay put while the page arrives.
function suspended(element: ReactNode) {
  return (
    <Suspense
      fallback={
        <div aria-busy="true" className="pt-2">
          <Skeleton className="h-24 w-full rounded-2xl" />
          <Skeleton className="mt-4 h-16 w-full rounded-2xl" />
        </div>
      }
    >
      {element}
    </Suspense>
  )
}

// Data mode, not framework mode: TanStack Query owns the cache, and a second
// cache with its own revalidation would only disagree with the first.
//
// The student surface sits outside the shell on purpose: it has no staff
// session, no navigation and no identity beyond the W-code the student types.
export const router = createBrowserRouter([
  {
    path: '/login',
    element: suspended(<LoginRoute />),
    errorElement: <RouteLoadError />,
  },
  {
    path: '/student/login',
    element: suspended(<StudentLoginRoute />),
    errorElement: <RouteLoadError />,
  },
  {
    // The pivot frame: one shell and tab bar across the three pocket pages,
    // so the tab pill can glide and scroll restores per page. Pages render
    // content only.
    element: <PocketFrame />,
    errorElement: <RouteLoadError />,
    children: [
      { path: '/student', element: suspended(<StudentHomeRoute />) },
      { path: '/student/rewards', element: suspended(<StudentRewardsRoute />) },
      { path: '/student/bag', element: suspended(<StudentBagRoute />) },
      { path: '/student/courses/:courseId', element: suspended(<StudentCourseRoute />) },
    ],
  },
  {
    path: '/checkin/:token',
    element: suspended(<CheckInRoute />),
    errorElement: <RouteLoadError />,
  },
  {
    path: '/',
    element: suspended(<LandingRoute />),
    errorElement: <RouteLoadError />,
  },
  {
    element: <AppShell />,
    errorElement: <RouteError />,
    children: [
      { path: 'courses', element: suspended(<CoursesRoute />) },
      { path: 'courses/:courseId', element: suspended(<CourseClassesRoute />) },
      { path: 'rooms/:sessionId', element: suspended(<RoomRoute />) },
      { path: 'rooms/:sessionId/absences', element: suspended(<AbsencesRoute />) },
      { path: 'rewards', element: suspended(<RewardsRoute />) },
      { path: 'rewards/redemptions', element: suspended(<RedemptionsRoute />) },
      { path: 'students/:studentId', element: suspended(<LedgerRoute />) },
      { path: 'points', element: suspended(<PointsRoute />) },
      { path: 'admin/courses', element: suspended(<AdminCoursesRoute />) },
      { path: 'admin/courses/:courseId/enrol', element: suspended(<EnrolRoute />) },
      { path: 'admin/campaigns', element: suspended(<AdminCampaignsRoute />) },
      { path: 'admin/students', element: suspended(<AdminStudentsRoute />) },
      { path: 'admin/staff', element: suspended(<AdminStaffRoute />) },
      { path: 'admin/migration', element: suspended(<AdminMigrationRoute />) },
      { path: 'admin/roles', element: suspended(<AdminRolesRoute />) },
      { path: 'admin/audit', element: suspended(<AdminAuditRoute />) },
      { path: 'account', element: suspended(<AccountRoute />) },
    ],
  },
  { path: '*', element: <NotFound /> },
])

function PocketFrame() {
  return (
    <StudentPocketProvider kind={{ type: 'login' }}>
      <StudentShell tabs footer={<PocketTabs />}>
        <PocketTopBar />
        <Outlet />
      </StudentShell>
      <ScrollRestoration />
    </StudentPocketProvider>
  )
}

// The QR scanner, lazy: PocketTopBar sits in the entry-adjacent frame,
// and the decoder must not ride along (router header rule). It loads
// with the other scanner copies' chunk when Scan is first tapped.
const LazyQrScanner = lazy(() =>
  import('../shared/ui/qr-scanner').then((m) => ({ default: m.QrScanner })),
)

// PocketTopBar is the frame's persistent strip: the mark on the left, a
// permanent Scan button and the one balance pill on the right — same
// place on every pocket page, so both become muscle memory. It renders
// outside <Outlet />, so it never remounts or re-animates between tabs;
// pages dropped their own duplicate pills and balance blocks. Home is
// the exception: its slim points card carries the balance there.
function PocketTopBar() {
  const { balance } = useStudentPocket()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const [scanning, setScanning] = useState(false)
  return (
    <div className="flex items-center justify-between gap-3 pb-5 pt-1">
      <WarwickMark className="h-6 w-auto" />
      <span className="flex shrink-0 items-center gap-2">
        <button
          type="button"
          aria-label="Scan QR code to check in"
          onClick={() => setScanning(true)}
          className="flex min-h-touch items-center gap-1.5 rounded-full bg-tealsoft px-3.5 text-sub font-semibold text-tealdeep transition-opacity hover:opacity-80"
        >
          <CameraIcon />
          <span>Scan</span>
        </button>
        {pathname === '/student' ? null : (
          <Link
            to="/student/rewards"
            aria-label="Your points, view rewards"
            className="flex min-h-touch shrink-0 items-center gap-1.5 rounded-full bg-subtle px-3.5 text-sub font-medium text-ink"
          >
            <BalanceNumber value={balance} /> <span>points</span>
          </Link>
        )}
      </span>
      {scanning ? (
        <Suspense fallback={null}>
          <LazyQrScanner
            open
            onClose={() => setScanning(false)}
            onScanned={(token) => {
              setScanning(false)
              navigate('/checkin/' + encodeURIComponent(token))
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

// PocketTabs feeds the bottom bar its accents from the same snapshots the
// pages read: a count on Bag while anything awaits pickup, a dot on
// Rewards when something is redeemable now or the nearest reward is close.
function PocketTabs() {
  const { bag, catalogue, balance, nearestReward } = useStudentPocket()
  const awaiting = (bag.data?.bag ?? []).filter((row) => row.status === 'awaiting').length
  const canRedeem = (catalogue.data?.rewards ?? []).some((rw) => !rw.redeemed && rw.points <= balance)
  return <StudentTabs bagCount={awaiting} rewardsAccent={canRedeem || nearestReward !== null} />
}

// The load-failure screen behind recoverable(): reached only when even a
// fresh reload cannot fetch the page's chunk (server down, chunk really
// gone). The offer is always a reload.
function RouteLoadError() {
  return (
    <main className="mx-auto max-w-narrow px-6 py-24">
      <h1 className="text-xl">This page could not load</h1>
      <p className="mt-3 text-body">
        The connection dropped or the app was just updated. Reload the page and try again.
      </p>
      <Button className="mt-6" onClick={() => window.location.reload()}>
        Reload page
      </Button>
    </main>
  )
}

function RouteError() {
  return (
    <main className="mx-auto max-w-narrow px-6 py-24">
      <h1 className="text-xl">This page could not load</h1>
      <p className="mt-3 text-body">
        Something on our side failed. Reload the page, and if it happens again tell
        the administrator with the time it happened.
      </p>
      <a
        href="/courses"
        className="mt-6 inline-flex h-10 items-center rounded-md bg-tealdeep px-4 text-base font-medium text-surface"
      >
        Back to courses
      </a>
    </main>
  )
}

function NotFound() {
  // The catch-all serves every tree: a mistyped student or check-in path
  // belongs back at the front door, not on the staff courses page.
  const { pathname } = useLocation()
  const studentTree = pathname.startsWith('/student') || pathname.startsWith('/checkin')
  return (
    <main className="mx-auto max-w-narrow px-6 py-24">
      <h1 className="text-xl">That page does not exist</h1>
      <a
        href={studentTree ? '/' : '/courses'}
        className="mt-6 inline-flex h-10 items-center rounded-md bg-tealdeep px-4 text-base font-medium text-surface"
      >
        {studentTree ? 'Back to start' : 'Back to courses'}
      </a>
    </main>
  )
}

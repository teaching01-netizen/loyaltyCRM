import { lazy, Suspense, useState, type ReactNode } from 'react'
import { createBrowserRouter, Navigate, Outlet, ScrollRestoration, useLocation, useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { signOutStudent } from '../shared/api/ops/session'
import { Button } from '../shared/ui/button'
import { ErrorBanner, QrIcon, Skeleton, Spinner, StudentShell, StudentTabs, WarwickLogo } from '../shared/ui/student'
import { StudentPocketProvider, useStudentPocket } from '../shared/student-data'
import { AppShell } from './shell'
import { loadClasses, loadRoom } from './attendance-intent'
import { recoverable } from './chunk-recovery'
import { DocumentTitle } from './document-title'

// Every route page is a lazy chunk. The student pocket must not download
// the staff admin surfaces (or the reverse) to render its first screen:
// each page loads its own code on navigation, and shared chrome (shells,
// tab bar) stays in the entry chunk. Heavy libraries follow the same rule
// inside their pages -- e.g. the QR decoder loads only when a camera opens.
// recoverable() adds stale-deploy and error-screen recovery around each
// lazy import (see chunk-recovery.ts).

const LoginRoute = lazy(() => recoverable(() => import('../routes/login').then((m) => ({ default: m.LoginRoute }))))
const CoursesRoute = lazy(() => recoverable(() => import('../routes/courses').then((m) => ({ default: m.CoursesRoute }))))
const CourseClassesRoute = lazy(() => recoverable(() => loadClasses().then((m) => ({ default: m.CourseClassesRoute }))))
const RoomRoute = lazy(() => recoverable(() => loadRoom().then((m) => ({ default: m.RoomRoute }))))
const AdminAuditRoute = lazy(() => recoverable(() => import('../routes/admin-audit').then((m) => ({ default: m.AdminAuditRoute }))))
const AdminRolesRoute = lazy(() => recoverable(() => import('../routes/admin-roles').then((m) => ({ default: m.AdminRolesRoute }))))
const AccountRoute = lazy(() => recoverable(() => import('../routes/account').then((m) => ({ default: m.AccountRoute }))))
const ChangePasswordRoute = lazy(() => recoverable(() => import('../routes/change-password').then((m) => ({ default: m.ChangePasswordRoute }))))
const LandingRoute = lazy(() => recoverable(() => import('../routes/landing').then((m) => ({ default: m.LandingRoute }))))
const StudentLoginRoute = lazy(() => recoverable(() => import('../routes/student-login').then((m) => ({ default: m.StudentLoginRoute }))))
const StudentHomeRoute = lazy(() => recoverable(() => import('../routes/student-home').then((m) => ({ default: m.StudentHomeRoute }))))
const StudentRewardsRoute = lazy(() => recoverable(() => import('../routes/student-rewards').then((m) => ({ default: m.StudentRewardsRoute }))))
const StudentBagRoute = lazy(() => recoverable(() => import('../routes/student-bag').then((m) => ({ default: m.StudentBagRoute }))))
const StudentDevicesRoute = lazy(() => recoverable(() => import('../routes/student-devices').then((m) => ({ default: m.StudentDevicesRoute }))))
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
// Top-level pages carry their own DocumentTitle; the shell routes (AppShell,
// PocketFrame) render one for every child. Each route declares its page name
// in `handle.title` for document.title (WCAG 2.4.2).
function page(element: ReactNode) {
  return suspended(
    <>
      <DocumentTitle />
      {element}
    </>,
  )
}

export const router = createBrowserRouter([
  {
    path: '/login',
    element: page(<LoginRoute />),
    errorElement: <RouteLoadError />,
    handle: { title: 'Staff sign in' },
  },
  {
    path: '/student/login',
    element: page(<StudentLoginRoute />),
    errorElement: <RouteLoadError />,
    handle: { title: 'Student sign in' },
  },
  {
    // The pivot frame: one shell and tab bar across the three pocket pages,
    // so the tab pill can glide and scroll restores per page. Pages render
    // content only.
    element: <PocketFrame />,
    errorElement: <RouteLoadError />,
    children: [
      { path: '/student', element: suspended(<StudentHomeRoute />), handle: { title: 'Classes' } },
      { path: '/student/rewards', element: suspended(<StudentRewardsRoute />), handle: { title: 'Rewards' } },
      { path: '/student/bag', element: suspended(<StudentBagRoute />), handle: { title: 'Bag' } },
      { path: '/student/devices', element: suspended(<StudentDevicesRoute />), handle: { title: 'Your devices' } },
      { path: '/student/courses/:courseId', element: suspended(<StudentCourseRoute />), handle: { title: 'Course' } },
    ],
  },
  {
    path: '/checkin/:token',
    element: page(<CheckInRoute />),
    errorElement: <RouteLoadError />,
    handle: { title: 'Check-in' },
  },
  {
    path: '/',
    element: page(<LandingRoute />),
    errorElement: <RouteLoadError />,
    handle: { title: 'Class check-in' },
  },
  {
    element: <AppShell />,
    errorElement: <RouteError />,
    children: [
      { path: 'courses', element: suspended(<CoursesRoute />), handle: { title: 'Class attendance' } },
      { path: 'courses/:courseId', element: suspended(<CourseClassesRoute />), handle: { title: 'Course classes' } },
      { path: 'rooms/:sessionId', element: suspended(<RoomRoute />), handle: { title: 'Class room' } },
      { path: 'rooms/:sessionId/absences', element: suspended(<AbsencesRoute />), handle: { title: 'Absences' } },
      { path: 'rewards', element: suspended(<RewardsRoute />), handle: { title: 'Rewards' } },
      { path: 'rewards/redemptions', element: suspended(<RedemptionsRoute />), handle: { title: 'Redemptions' } },
      { path: 'students/:studentId', element: suspended(<LedgerRoute />), handle: { title: 'Student ledger' } },
      { path: 'points', element: suspended(<PointsRoute />), handle: { title: 'Points' } },
      { path: 'admin/courses', element: suspended(<AdminCoursesRoute />), handle: { title: 'Courses admin' } },
      { path: 'admin/courses/:courseId/enrol', element: suspended(<EnrolRoute />), handle: { title: 'Enrolment' } },
      { path: 'admin/campaigns', element: suspended(<AdminCampaignsRoute />), handle: { title: 'Campaigns' } },
      { path: 'admin/students', element: suspended(<AdminStudentsRoute />), handle: { title: 'Students admin' } },
      { path: 'admin/staff', element: suspended(<AdminStaffRoute />), handle: { title: 'Staff' } },
      { path: 'admin/migration', element: suspended(<AdminMigrationRoute />), handle: { title: 'Migration & sync' } },
      { path: 'admin/roles', element: suspended(<AdminRolesRoute />), handle: { title: 'Roles' } },
      { path: 'admin/audit', element: suspended(<AdminAuditRoute />), handle: { title: 'Audit log' } },
      { path: 'account', element: suspended(<AccountRoute />), handle: { title: 'Account' } },
      { path: 'account/password', element: suspended(<ChangePasswordRoute />), handle: { title: 'Change password' } },
      { path: 'account/mfa', element: <Navigate to="/account" replace />, handle: { title: 'Account' } },
    ],
  },
  { path: '/login/mfa', element: <Navigate to="/login" replace />, handle: { title: 'Staff sign in' } },
  { path: '*', element: page(<NotFound />), handle: { title: 'Page not found' } },
])

function PocketFrame() {
  return (
    <StudentPocketProvider kind={{ type: 'login' }}>
      <DocumentTitle />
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

// Classes owns its scanner. Other tabs retain a secondary shortcut.
function PocketTopBar() {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const [scanning, setScanning] = useState(false)
  const client = useQueryClient()
  const { identity, bag, redeem, cancel, sessionChanged } = useStudentPocket()
  const [leaving, setLeaving] = useState(false)
  const [failed, setFailed] = useState(false)
  async function signOut() {
    setLeaving(true)
    setFailed(false)
    try {
      await signOutStudent(client)
      navigate('/student/login', { replace: true })
    } catch {
      setLeaving(false)
      setFailed(true)
    }
  }
  return (
    <div className="student-top flex flex-wrap items-center justify-between gap-3">
      {identity ? (
        <div className="min-w-min flex-1">
          <p className="font-medium">{identity.nickname || identity.full_name}</p>
          <p className="whitespace-nowrap font-mono text-sub text-secondary">{identity.wcode}</p>
        </div>
      ) : <WarwickLogo className="h-8 w-auto" />}
      <button type="button" disabled={leaving || redeem.isPending || cancel.isPending} className="min-h-touch text-secondary underline underline-offset-4" onClick={signOut}>
        {leaving ? 'Signing out…' : 'Sign out'}
      </button>
      {!/^\/student(?:\/courses\/[^/]+)?\/?$/.test(pathname) && <button
        type="button"
        aria-label="Scan QR code to check in"
        onClick={() => setScanning(true)}
        className="student-scan"
      >
        {scanning ? <Spinner /> : <QrIcon />}
        <span>Scan</span>
      </button>}
      {sessionChanged && <ErrorBanner message="Student session changed on this device. Check the name and student number." />}
      {failed && <ErrorBanner message="Couldn’t confirm sign-out. Check your connection and try signing out again." />}
      {!identity && bag.isError && <button className="min-h-touch text-tealdeep" onClick={() => void bag.refetch()}>Couldn’t check your name. Try again</button>}
      {scanning ? (
        <Suspense fallback={<p role="status">Opening scanner…</p>}>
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
  const { pathname } = useLocation()
  const studentEntry = pathname === '/' || pathname.startsWith('/student') || pathname.startsWith('/checkin')
  return (
    <main className="mx-auto max-w-narrow px-6 py-24">
      <h1 className="text-xl">This page could not load</h1>
      <p className="mt-3 text-body">
        The connection dropped or the app was just updated. Reload the page and try again.
      </p>
      {studentEntry && <a className="mt-4 flex min-h-touch items-center text-tealdeep" href="/">Back to start</a>}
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

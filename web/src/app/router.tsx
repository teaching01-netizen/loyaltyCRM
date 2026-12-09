import { lazy, Suspense, type ReactNode } from 'react'
import { createBrowserRouter, Outlet, ScrollRestoration } from 'react-router-dom'
import { Skeleton, StudentShell, StudentTabs } from '../shared/ui/student'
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
const AbsencesRoute = lazy(() => recoverable(() => import('../routes/absences').then((m) => ({ default: m.AbsencesRoute }))))
const LedgerRoute = lazy(() => recoverable(() => import('../routes/ledger').then((m) => ({ default: m.LedgerRoute }))))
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
      { path: 'rooms/:sessionId', element: suspended(<RoomRoute />) },
      { path: 'rooms/:sessionId/absences', element: suspended(<AbsencesRoute />) },
      { path: 'rewards', element: suspended(<RewardsRoute />) },
      { path: 'rewards/redemptions', element: suspended(<RedemptionsRoute />) },
      { path: 'students/:studentId', element: suspended(<LedgerRoute />) },
      { path: 'admin/courses', element: suspended(<AdminCoursesRoute />) },
      { path: 'admin/courses/:courseId/enrol', element: suspended(<EnrolRoute />) },
      { path: 'admin/campaigns', element: suspended(<AdminCampaignsRoute />) },
      { path: 'admin/students', element: suspended(<AdminStudentsRoute />) },
      { path: 'admin/staff', element: suspended(<AdminStaffRoute />) },
      { path: 'admin/roles', element: suspended(<AdminRolesRoute />) },
      { path: 'admin/audit', element: suspended(<AdminAuditRoute />) },
      { path: 'account', element: suspended(<AccountRoute />) },
    ],
  },
  { path: '*', element: <NotFound /> },
])

function PocketFrame() {
  return (
    <>
      <StudentShell tabs>
        <Outlet />
        <StudentTabs />
      </StudentShell>
      <ScrollRestoration />
    </>
  )
}

// The load-failure screen behind recoverable(): reached only when even a
// fresh reload cannot fetch the page's chunk (server down, chunk really
// gone). Student-facing routes speak Thai; the offer is always a reload.
function RouteLoadError() {
  const studentFacing =
    window.location.pathname.startsWith('/student') ||
    window.location.pathname.startsWith('/checkin') ||
    window.location.pathname === '/'
  return (
    <main className="mx-auto max-w-[40rem] px-6 py-24">
      <h1 className="text-xl">
        {studentFacing ? 'เปิดหน้านี้ไม่ได้' : 'This page could not load'}
      </h1>
      <p className="mt-3 text-body">
        {studentFacing
          ? 'การเชื่อมต่อขาดหรือแอปเพิ่งอัปเดต ลองโหลดหน้าใหม่อีกครั้ง'
          : 'The connection dropped or the app was just updated. Reload the page and try again.'}
      </p>
      <button
        type="button"
        onClick={() => window.location.reload()}
        className="mt-6 inline-flex h-10 items-center rounded-md bg-tealdeep px-4 text-base font-medium text-surface"
      >
        {studentFacing ? 'โหลดหน้าใหม่' : 'Reload page'}
      </button>
    </main>
  )
}

function RouteError() {
  return (
    <main className="mx-auto max-w-[40rem] px-6 py-24">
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
  return (
    <main className="mx-auto max-w-[40rem] px-6 py-24">
      <h1 className="text-xl">That page does not exist</h1>
      <a
        href="/courses"
        className="mt-6 inline-flex h-10 items-center rounded-md bg-tealdeep px-4 text-base font-medium text-surface"
      >
        Back to courses
      </a>
    </main>
  )
}

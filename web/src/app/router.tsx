import { createBrowserRouter, Outlet, ScrollRestoration } from 'react-router-dom'
import { StudentShell, StudentTabs } from '../shared/ui/student'
import { AppShell } from './shell'
import { LoginRoute } from '../routes/login'
import { CoursesRoute } from '../routes/courses'
import { RoomRoute } from '../routes/room'
import { AdminAuditRoute } from '../routes/admin-audit'
import { AdminRolesRoute } from '../routes/admin-roles'
import { AccountRoute } from '../routes/account'
import { LandingRoute } from '../routes/landing'
import { StudentLoginRoute } from '../routes/student-login'
import { StudentHomeRoute } from '../routes/student-home'
import { StudentRewardsRoute } from '../routes/student-rewards'
import { StudentBagRoute } from '../routes/student-bag'
import { StudentCourseRoute } from '../routes/student-course'
import { RewardsRoute } from '../routes/rewards'
import { RedemptionsRoute } from '../routes/redemptions'
import { AdminCoursesRoute, EnrolRoute } from '../routes/admin-courses'
import { AdminCampaignsRoute } from '../routes/admin-campaigns'
import { AdminStudentsRoute } from '../routes/admin-students'
import { AdminStaffRoute } from '../routes/admin-staff'
import { AbsencesRoute } from '../routes/absences'
import { LedgerRoute } from '../routes/ledger'
import { CheckInRoute } from '../routes/checkin'

// Data mode, not framework mode: TanStack Query owns the cache, and a second
// cache with its own revalidation would only disagree with the first.
//
// The student surface sits outside the shell on purpose: it has no staff
// session, no navigation and no identity beyond the W-code the student types.
export const router = createBrowserRouter([
  {
    path: '/login',
    element: <LoginRoute />,
  },
  {
    path: '/student/login',
    element: <StudentLoginRoute />,
  },
  {
    // The pivot frame: one shell and tab bar across the three pocket pages,
    // so the tab pill can glide and scroll restores per page. Pages render
    // content only.
    element: <PocketFrame />,
    children: [
      { path: '/student', element: <StudentHomeRoute /> },
      { path: '/student/rewards', element: <StudentRewardsRoute /> },
      { path: '/student/bag', element: <StudentBagRoute /> },
      { path: '/student/courses/:courseId', element: <StudentCourseRoute /> },
    ],
  },
  {
    path: '/checkin/:token',
    element: <CheckInRoute />,
  },
  {
    path: '/',
    element: <LandingRoute />,
  },
  {
    element: <AppShell />,
    errorElement: <RouteError />,
    children: [
      { path: 'courses', element: <CoursesRoute /> },
      { path: 'rooms/:sessionId', element: <RoomRoute /> },
      { path: 'rooms/:sessionId/absences', element: <AbsencesRoute /> },
      { path: 'rewards', element: <RewardsRoute /> },
      { path: 'rewards/redemptions', element: <RedemptionsRoute /> },
      { path: 'students/:studentId', element: <LedgerRoute /> },
      { path: 'admin/courses', element: <AdminCoursesRoute /> },
      { path: 'admin/courses/:courseId/enrol', element: <EnrolRoute /> },
      { path: 'admin/campaigns', element: <AdminCampaignsRoute /> },
      { path: 'admin/students', element: <AdminStudentsRoute /> },
      { path: 'admin/staff', element: <AdminStaffRoute /> },
      { path: 'admin/roles', element: <AdminRolesRoute /> },
      { path: 'admin/audit', element: <AdminAuditRoute /> },
      { path: 'account', element: <AccountRoute /> },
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

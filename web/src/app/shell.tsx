import { useEffect, useRef, useState } from 'react'
import { NavLink, Navigate, Outlet, ScrollRestoration, useBlocker, useLocation, useNavigationType } from 'react-router-dom'
import { hasDraft } from '../shared/drafts'
import { staffDestination } from '../routes/login'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail, ProblemError } from '../shared/api/client'
import { BottomDialog, ConfirmDialog } from '../shared/ui/dialog'
import { meQuery, signOutStaff } from '../shared/api/ops/session'
import { queryGate } from '../shared/ui/async'
import type { Permission } from '../shared/api/types'
import { WarwickLogo, WarwickMark } from '../shared/ui/student'
import { Button } from '../shared/ui/button'
import { TextLink } from '../shared/ui/link'
import { DocumentTitle } from './document-title'

// The rail appears in landscape and on larger screens. Keep its preference across rotation.
function initialRail() {
  try {
    const saved = localStorage.getItem('warwick.staff.rail')
    if (saved) return saved === 'expanded'
  } catch { /* Storage can be unavailable in a private window. */ }
  return true
}

export function AppShell() {
  const me = useQuery(meQuery)
  const can = (p: Permission) => me.data?.permissions.includes(p) ?? false
  const location = useLocation()
  const navigationType = useNavigationType()
  const target = location.pathname + location.search + location.hash
  const next = /^\/account\/password$/.test(location.pathname)
    ? new URLSearchParams(location.search).get('next') ?? target : target
  const required = staffPermission(location.pathname)
  const client = useQueryClient()
  const [expired, setExpired] = useState(false)
  useEffect(() => {
    const onExpiry = () => setExpired(true)
    window.addEventListener('staff-session-ended', onExpiry)
    return () => window.removeEventListener('staff-session-ended', onExpiry)
  }, [])
  const resume = useMutation({
    mutationFn: async () => {
      const session = await meQuery.queryFn()
      if (!session.user_id || session.user_id !== me.data?.user_id)
        throw new Error('Sign in with the same account to resume this draft.')
      if (session.must_change_password)
        throw new Error('Complete sign-in in the other tab first.')
      return session
    },
    onSuccess: session => {
      client.setQueryData(meQuery.queryKey, session)
      setExpired(false)
    },
  })
  const blocker = useBlocker(({currentLocation, nextLocation}) => {
    if (currentLocation.pathname !== nextLocation.pathname ||
        (currentLocation.pathname === '/points' && currentLocation.hash !== nextLocation.hash)) return hasDraft()
    return currentLocation.search !== nextLocation.search &&
      document.querySelector('[data-discard-on-filter="true"]') !== null
  })
  useEffect(() => {
    const protect = (event: BeforeUnloadEvent) => {
      if (!hasDraft()) return
      event.preventDefault()
      event.returnValue = true
    }
    window.addEventListener('beforeunload', protect)
    return () => window.removeEventListener('beforeunload', protect)
  }, [])
  const mainRef = useRef<HTMLElement>(null)
  const area = location.pathname.startsWith('/admin/') ? 'Administration'
    : /^\/(courses|rooms)/.test(location.pathname) ? 'Attendance'
    : /^\/(rewards|points)/.test(location.pathname) ? 'Points & rewards'
    : location.pathname.startsWith('/students/') ? 'Students' : 'Staff workspace'
  useEffect(() => {
    function focusSearch(event: KeyboardEvent) {
      if (event.key !== '/' || event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey ||
          event.isComposing || document.querySelector('[role="dialog"]') ||
          document.activeElement?.closest('input,textarea,select,[contenteditable]')) return
      const field = mainRef.current?.querySelector<HTMLInputElement>('input[type="search"]:enabled')
      if (field?.getClientRects().length) {
        event.preventDefault()
        field.focus()
        field.select()
      }
    }
    document.addEventListener('keydown', focusSearch)
    return () => document.removeEventListener('keydown', focusSearch)
  }, [])
  const [expanded, setExpanded] = useState(initialRail)
  function toggleRail() {
    setExpanded(!expanded)
    try {
      localStorage.setItem('warwick.staff.rail', expanded ? 'compact' : 'expanded')
    } catch { /* Keep the in-memory preference. */ }
  }

  // Push navigations land focus on the page heading, matching the student
  // shell: keyboard and screen-reader users start at the new page, not at
  // the sidebar link they pressed. Back/forward (POP) restores scroll
  // instead and never steals focus.
  useEffect(() => {
    if (navigationType !== 'PUSH') return
    const main = mainRef.current
    if (!main) return
    const heading = main.querySelector<HTMLElement>('h1') ?? main
    heading.tabIndex = -1
    heading.focus({ preventScroll: true })
  }, [location.pathname, navigationType])

  // A signed-out visitor on a staff route belongs at the staff door, not in a
  // shell with no navigation. Only a 401 is a sign-out: a 5xx or a dropped
  // connection is a failed load, not an ended session, and bounces a
  // signed-in teacher to the login door for a server hiccup. Other errors
  // fall through to the shell with the retry gate in the main area.
  if (!me.data && me.isError && me.error instanceof ProblemError && me.error.problem.status === 401) {
    return <Navigate to={'/login?next=' + encodeURIComponent(next)} replace />
  }

  if (me.data?.must_change_password) {
    const step = staffDestination(me.data, next)
    if (!step.startsWith(location.pathname + '?')) return <Navigate to={step} replace />
  }
  return (
    <div className="staff-ui flex min-h-[100dvh] bg-surface">
      <DocumentTitle />
      <a href="#staff-content" onClick={event => {
        event.preventDefault()
        mainRef.current?.focus()
      }} className="sr-only focus:not-sr-only focus:fixed focus:z-50 focus:bg-surface focus:p-3">Skip to content</a>
      <ScrollRestoration />
      {blocker.state === 'blocked' && <ConfirmDialog open title="Discard unsaved changes?"
        description="Leaving this page will discard your unsaved changes."
        confirmLabel="Discard and leave" onClose={blocker.reset} onConfirm={blocker.proceed} />}
      <aside
        className={[
          'sticky top-0 hidden h-[100dvh] shrink-0 flex-col overflow-hidden border-r border-line bg-canvas transition-[width] duration-150 motion-reduce:transition-none lg:flex',
          expanded ? 'w-52 xl:w-60' : 'w-[68px]',
        ].join(' ')}
      >
        <div className="flex h-16 shrink-0 items-center justify-center">
          {expanded ? <WarwickLogo className="w-32" /> : <WarwickMark className="w-7" />}
        </div>
        <nav id="staff-navigation" aria-label="Main" className="flex flex-1 flex-col overflow-y-auto px-3 py-4">
          <RailItem to="/courses" expanded={expanded} label="Class Attendance" icon={<GridIcon />} />

          {can('course') || can('campaign') || can('student') ? (
            <RailGroup label="Admin" expanded={expanded}>
              {can('course') ? (
                <RailItem to="/admin/courses" expanded={expanded} label="Courses" icon={<LayersIcon />} />
              ) : null}
              {can('campaign') ? (
                <RailItem to="/admin/campaigns" expanded={expanded} label="Campaigns" icon={<RuleIcon />} />
              ) : null}
              {can('student') ? (
                <RailItem to="/admin/students" expanded={expanded} label="Students" icon={<PeopleIcon />} />
              ) : null}
            </RailGroup>
          ) : null}

          {can('reward') || can('redemption') || can('point') ? (
            <RailGroup label="Points & rewards" expanded={expanded}>
              {can('reward') && <RailItem to="/rewards" end expanded={expanded} label="Rewards" icon={<GiftIcon />} />}
              {can('redemption') && <RailItem to="/rewards/redemptions" expanded={expanded} label="Redemptions" icon={<InboxIcon />} />}
              {can('point') && <RailItem to="/points" expanded={expanded} label="Points" icon={<LineIcon path="M3 7h18l-4-4M21 17H3l4 4" />} />}
            </RailGroup>
          ) : null}

          {can('role_permission') || can('administrator') ? (
            <RailGroup label="System" expanded={expanded}>
              {can('administrator') && <RailItem to="/admin/staff" expanded={expanded} label="Staff" icon={<LineIcon path="M16 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0M4 21v-2a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v2" />} />}
              {can('role_permission') && <RailItem to="/admin/roles" expanded={expanded} label="Roles" icon={<ShieldIcon />} />}
              {can('administrator') && <RailItem to="/admin/audit" expanded={expanded} label="Audit" icon={<LineIcon path="M4 4v6h6M4 10a8.5 8.5 0 1 1 .6 6M12 8v5l3 2" />} />}
              {can('administrator') && <RailItem to="/admin/migration" expanded={expanded} label="Migration & sync" icon={<LineIcon path="M3 10a9 9 0 0 1 16-4l2 3m0-6v6h-6M21 14a9 9 0 0 1-16 4l-2-3m0 6v-6h6" />} />}
            </RailGroup>
          ) : null}
        </nav>

      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <MobileBar can={can} signedIn={me.data !== undefined} />

        <header className="sticky top-0 z-header hidden h-16 items-center gap-4 border-b border-line bg-surface px-5 lg:flex">
          <button
            type="button"
            aria-expanded={expanded}
            aria-label={expanded ? 'Collapse navigation' : 'Expand navigation'}
            aria-controls="staff-navigation"
            onClick={toggleRail}
            className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-secondary hover:bg-subtle transition-[color,background-color,border-color,opacity,transform] hover:text-ink"
          >
            <svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
              <path d="M2 4h14M2 9h14M2 14h14" />
            </svg>
          </button>
          <span className="text-base font-medium text-secondary">{area}</span>
          <div className="flex-1" />
          <span className="hidden text-sub text-secondary xl:block" aria-hidden="true">
            <kbd className="rounded-sm border border-line bg-canvas px-1.5 py-0.5">/</kbd> Focus search
          </span>
          {me.data ? (
            <div className="flex items-center gap-4">
              <div className="hidden text-right lg:block">
                <p className="text-sub font-medium leading-tight text-ink">{me.data.full_name}</p>
                <p className="text-sub leading-tight text-secondary">{me.data.role}</p>
              </div>
              <TextLink to="/account">Account</TextLink>
              <SignOut />
            </div>
          ) : null}
        </header>

        <main id="staff-content" tabIndex={-1} ref={mainRef} className="min-w-0 flex-1 bg-surface px-5 pb-20 pt-7 md:px-6 xl:px-12 xl:pt-10">
          <div className="mx-auto max-w-content">
            {/* While the session loads (or fails non-401) the main area
                says so once, instead of rendering pages that read every
                permission-gated section as absent. */}
            {(expired || (me.data && me.error instanceof ProblemError && me.error.problem.status === 401)) &&
              <BottomDialog open dismissible={false} title="Your session ended" description="Your work is still here. Sign in with the same account in a new tab, then return to this tab." onOpenChange={() => {}}>
                <p className="mt-4">First, <a className="underline" target="_blank" rel="noopener noreferrer" href={'/login?next=' + encodeURIComponent(next)}>sign in again</a>.</p>
                {resume.error && <p role="alert">{resume.error.message}</p>}
                <Button pending={resume.isPending} pendingLabel="Checking session" onClick={() => resume.mutate()}>Resume work</Button>
                <a className="ml-3 underline" href={'/login?next=' + encodeURIComponent(next)}>Leave this page</a>
              </BottomDialog>}
            {!me.data ? queryGate(me, 'your session') : required && !can(required)
              ? <p role="alert">You don’t have access to this page. Ask an administrator to review your role.</p>
              : <>{me.isError && queryGate(me, 'your session')}<Outlet key={location.pathname} /></>}
          </div>
        </main>
      </div>
    </div>
  )
}

function LineIcon({ path }: { path: string }) {
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d={path} /></svg>
}

function RailItem({
  to,
  end,
  icon,
  label,
  expanded,
}: {
  to: string
  end?: boolean
  icon?: React.ReactNode
  label: string
  expanded: boolean
}) {
  return (
    <NavLink
      to={to}
      end={end}
      aria-label={label}
      title={label}
      className={({ isActive }) =>
        [
          'flex h-10 shrink-0 items-center gap-3 rounded-md transition-[color,background-color,border-color,opacity,transform] duration-140',
          expanded ? 'justify-start px-3' : 'justify-center px-0',
          isActive
            ? 'bg-tealsoft font-semibold text-tealdeep'
            : 'font-medium text-secondary hover:bg-subtle hover:text-ink',
        ].join(' ')
      }
    >
      <span aria-hidden="true" className="flex shrink-0 items-center [&>svg]:h-5 [&>svg]:w-5">
        {icon}
      </span>
      {expanded ? <span className="truncate text-base">{label}</span> : null}
    </NavLink>
  )
}

function RailGroup({
  label,
  expanded,
  children,
}: {
  label: string
  expanded: boolean
  children: React.ReactNode
}) {
  return (
    <div className="mt-4 border-t border-line pt-3">
      {expanded ? (
        <p className="px-3 pb-1.5 text-[11px] font-semibold uppercase tracking-wider text-secondary">{label}</p>
      ) : null}
      {children}
    </div>
  )
}

const permissions: Record<string, Permission> = {
  '/rooms': 'class_attendance', '/rewards/redemptions': 'redemption', '/rewards': 'reward',
  '/students': 'point', '/points': 'point', '/admin/students': 'student', '/admin/courses': 'course',
  '/admin/campaigns': 'campaign', '/admin/roles': 'role_permission', '/admin/staff': 'administrator',
  '/admin/audit': 'administrator', '/admin/migration': 'administrator',
}
export function staffPermission(path: string) {
  const key = Object.keys(permissions).find(prefix => (path.toLowerCase() + '/').startsWith(prefix + '/'))
  return key ? permissions[key] : undefined
}

function SignOut() {
  const [review, setReview] = useState(false)
  const logout = useMutation({
    mutationFn: signOutStaff,
    onSuccess: () => {
      // The user already confirmed discard. Avoid a second unload prompt.
      document.querySelectorAll('[data-staff-dirty="true"]').forEach(node => node.removeAttribute('data-staff-dirty'))
      window.location.assign('/login')
    },
  })
  const error = logout.isError ? problemDetail(logout.error, 'Could not sign out. Try again.') : null
  return <div>
    <Button aria-label="Sign out" size="sm" variant="secondary" pending={logout.isPending} pendingLabel="Signing out…"
      onClick={() => hasDraft() ? setReview(true) : logout.mutate()}>Sign out</Button>
    <ConfirmDialog open={review} title="Sign out and discard changes?"
      description="Your unsaved changes will be lost." confirmLabel="Discard and sign out"
      busy={logout.isPending} error={error} onConfirm={() => logout.mutate()}
      onClose={() => { setReview(false); logout.reset() }} />
    {!review && error && <p role="alert">{error}</p>}
  </div>
}

// MobileBar is the same destinations as the rail, where a 70px rail would
// leave nothing for content: the institute mark (not a second link —
// Class Attendance below is the bar's one /courses entry), that entry,
// and a Menu disclosure holding every remaining rail destination plus
// Account and Sign out, grouped and permission-gated exactly as the
// rail is. A native button + links, so the whole bar is keyboard-operable;
// Escape closes and returns focus to the button, and a navigation closes
// it too.
function MobileBar({ can, signedIn }: { can: (p: Permission) => boolean; signedIn: boolean }) {
  const [open, setOpen] = useState(false)
  const buttonRef = useRef<HTMLButtonElement>(null)
  const { pathname } = useLocation()

  useEffect(() => {
    setOpen(false)
  }, [pathname])

  return (
    <header
      className="sticky top-0 z-header w-full border-b border-line bg-surface lg:hidden"
      onKeyDown={(event) => {
        if (event.key === 'Escape' && open) {
          setOpen(false)
          buttonRef.current?.focus()
        }
      }}
    >
      <div className="flex h-12 items-center gap-1 px-3">
        <WarwickMark className="mr-1 h-4 w-auto shrink-0" />
        <nav aria-label="Main" className="min-w-0 flex-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
          <ul className="flex list-none items-center gap-1 [&>li]:list-none">
            <Item to="/courses" compact>
              Class Attendance
            </Item>
          </ul>
        </nav>
        <button
          ref={buttonRef}
          type="button"
          aria-expanded={open}
          aria-controls="mobile-nav-menu"
          onClick={() => setOpen((v) => !v)}
          className="inline-flex h-11 shrink-0 items-center gap-2 rounded-md px-3 text-sub font-semibold text-ink transition-[color,background-color,opacity,transform] duration-140 active:bg-subtle"
        >
          <svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
            <path d="M2 4h14M2 9h14M2 14h14" />
          </svg>
          Menu
        </button>
      </div>
      {open ? (
        <div id="mobile-nav-menu" className="max-h-[calc(100dvh-3rem)] overflow-y-auto overscroll-contain border-t border-line px-3 pb-4">
          <nav
            aria-label="All destinations" className="md:grid md:grid-cols-3 md:gap-x-4"
            onClick={(event) => {
              if ((event.target as HTMLElement).closest('a')) setOpen(false)
            }}
          >
            {can('course') || can('campaign') || can('student') ? (
              <MobileGroup label="Admin">
                {can('course') ? (
                  <Item to="/admin/courses" compact>
                    Courses
                  </Item>
                ) : null}
                {can('campaign') ? (
                  <Item to="/admin/campaigns" compact>
                    Campaigns
                  </Item>
                ) : null}
                {can('student') ? (
                  <Item to="/admin/students" compact>
                    Students
                  </Item>
                ) : null}
              </MobileGroup>
            ) : null}

            {can('reward') || can('redemption') || can('point') ? (
              <MobileGroup label="Points & rewards">
                {can('reward') && <Item to="/rewards" end compact>Rewards</Item>}
                {can('redemption') && <Item to="/rewards/redemptions" compact>Redemptions</Item>}
                {can('point') && <Item to="/points" compact>Points</Item>}
              </MobileGroup>
            ) : null}

            {can('role_permission') || can('administrator') ? (
              <MobileGroup label="System">
                {can('administrator') && <Item to="/admin/staff" compact>Staff</Item>}
                {can('role_permission') && <Item to="/admin/roles" compact>Roles</Item>}
                {can('administrator') && <Item to="/admin/audit" compact>Audit</Item>}
                {can('administrator') && <Item to="/admin/migration" compact>Migration & sync</Item>}
              </MobileGroup>
            ) : null}

            {signedIn ? (
              <div className="mt-4 border-t border-line pt-3 md:col-span-3 md:flex md:items-center md:justify-between">
                <ul className="list-none [&>li]:list-none">
                  <Item to="/account" compact>
                    Account
                  </Item>
                </ul>
                <SignOut />
              </div>
            ) : null}
          </nav>
        </div>
      ) : null}
    </header>
  )
}

function MobileGroup({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="mt-3">
      <p className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wide text-secondary">{label}</p>
      <ul className="list-none [&>li]:list-none">{children}</ul>
    </div>
  )
}

function Item({
  to,
  end,
  icon,
  compact,
  children,
}: {
  to: string
  end?: boolean
  icon?: React.ReactNode
  compact?: boolean
  children: React.ReactNode
}) {
  return (
    <li>
      <NavLink
        to={to}
        end={end}
        className={({ isActive }) =>
          [
            'flex items-center gap-2.5 whitespace-nowrap rounded-md text-sub active:bg-subtle transition-[color,background-color,border-color,opacity,transform] duration-140',
            compact ? 'h-11 shrink-0 px-3' : 'h-9 px-3',
            isActive ? 'bg-tealsoft font-semibold text-tealdeep' : 'text-body hover:text-ink',
          ].join(' ')
        }
      >
        {icon ? (
          <span aria-hidden="true" className="shrink-0 opacity-80">
            {icon}
          </span>
        ) : null}
        {children}
      </NavLink>
    </li>
  )
}

function GridIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <rect x="2" y="2" width="5" height="5" rx="1.2" />
      <rect x="9" y="2" width="5" height="5" rx="1.2" />
      <rect x="2" y="9" width="5" height="5" rx="1.2" />
      <rect x="9" y="9" width="5" height="5" rx="1.2" />
    </svg>
  )
}

function GiftIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <path d="M2 6h12v2H2zM3 8h10v5H3zM8 6v7M8 6S6.8 2.4 5.2 2.8C4 3.1 4 5 5.6 5.4 6.6 5.7 8 6 8 6zm0 0s1.2-3.6 2.8-3.2C12 3.1 12 5 10.4 5.4 8.6 5.7 8 6 8 6z" />
    </svg>
  )
}

function InboxIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <path d="M2 9.5V13a1 1 0 001 1h10a1 1 0 001-1V9.5" />
      <path d="M2 9.5h3.2l.9 1.7h3.8l.9-1.7H14" />
      <path d="M3.4 9.5L5 2.6h6l1.6 6.9" />
    </svg>
  )
}

function LayersIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <path d="M8 2l6 3-6 3-6-3 6-3z" />
      <path d="M2 8l6 3 6-3M2 11l6 3 6-3" />
    </svg>
  )
}

function RuleIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <path d="M3 4h10M3 8h6M3 12h8" />
      <circle cx="12" cy="8" r="1.6" />
    </svg>
  )
}

function PeopleIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <circle cx="6" cy="5.5" r="2.4" />
      <path d="M1.8 13.2c0-2.1 1.9-3.4 4.2-3.4s4.2 1.3 4.2 3.4" />
      <path d="M11 3.4a2.4 2.4 0 010 4.6M12 9.9c1.3.4 2.2 1.5 2.2 3.3" />
    </svg>
  )
}

function ShieldIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8">
      <path d="M8 1.8l5 1.6v4.2c0 3.1-2.1 5.6-5 6.6-2.9-1-5-3.5-5-6.6V3.4l5-1.6z" />
      <path d="M6.1 7.8l1.4 1.4 2.5-2.6" />
    </svg>
  )
}
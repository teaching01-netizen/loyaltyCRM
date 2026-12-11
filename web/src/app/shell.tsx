import { useEffect, useRef, useState } from 'react'
import { NavLink, Navigate, Outlet, ScrollRestoration, useLocation, useNavigationType } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ProblemError } from '../shared/api/client'
import { meQuery, signOutStaff } from '../shared/api/ops/session'
import { queryGate } from '../shared/ui/async'
import type { Permission } from '../shared/api/types'
import { WarwickLogo, WarwickMark } from '../shared/ui/student'
import { Button } from '../shared/ui/button'
import { TextLink } from '../shared/ui/link'

// The staff shell, dressed like the source Warwick admin: a charcoal
// icon rail (70px, expands to 220px from the top-bar toggle) and a white
// top bar with the institute mark. Content is the white page itself —
// panels are defined by their borders, not by shadows on grey.
export function AppShell() {
  const me = useQuery(meQuery)
  const can = (p: Permission) => me.data?.permissions.includes(p) ?? false
  const location = useLocation()
  const navigationType = useNavigationType()
  const mainRef = useRef<HTMLElement>(null)
  const [expanded, setExpanded] = useState(false)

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
  if (me.isError && me.error instanceof ProblemError && me.error.problem.status === 401) {
    return <Navigate to="/login" replace />
  }

  return (
    <div className="flex min-h-[100dvh] bg-canvas">
      <ScrollRestoration />
      <aside
        className={[
          'sticky top-0 hidden h-[100dvh] shrink-0 flex-col bg-rail text-white transition-[width] duration-[260ms] ease-spring md:flex',
          expanded ? 'w-[220px]' : 'w-[70px]',
        ].join(' ')}
      >
        {expanded ? (
          <div className="px-5 pb-2 pt-4">
            <WarwickLogo className="h-6 w-auto [filter:brightness(0)_invert(1)]" />
          </div>
        ) : null}

        {/* Order follows the source Warwick admin: Class Attendance,
            Courses, Campaigns, Students, Rewards, Points, Security.
            Sign out stays last in the top bar identity block. */}
        <nav aria-label="Main" className="mt-1 flex flex-1 flex-col overflow-y-auto">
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

          {can('reward') || can('redemption') ? (
            <RailGroup label="Rewards" expanded={expanded}>
              {can('reward') ? (
                <RailItem to="/rewards" end expanded={expanded} label="Rewards" icon={<GiftIcon />} />
              ) : null}
              {can('redemption') ? (
                <RailItem to="/rewards/redemptions" expanded={expanded} label="Redemptions" icon={<InboxIcon />} />
              ) : null}
            </RailGroup>
          ) : null}

          {can('point') ? (
            <RailGroup label="Points" expanded={expanded}>
              <RailItem to="/points" expanded={expanded} label="Movement" icon={<RuleIcon />} />
            </RailGroup>
          ) : null}

          {can('administrator') ? (
            <RailGroup label="Data" expanded={expanded}>
              <RailItem to="/admin/migration" expanded={expanded} label="Migration & sync" icon={<RuleIcon />} />
            </RailGroup>
          ) : null}

          {can('role_permission') || can('administrator') ? (
            <RailGroup label="Security" expanded={expanded}>
              {can('role_permission') ? (
                <RailItem to="/admin/roles" expanded={expanded} label="Roles" icon={<ShieldIcon />} />
              ) : null}
              {can('administrator') ? (
                <RailItem to="/admin/audit" expanded={expanded} label="Audit" icon={<RuleIcon />} />
              ) : null}
              {can('administrator') ? (
                <RailItem to="/admin/staff" expanded={expanded} label="Staff" icon={<ShieldIcon />} />
              ) : null}
            </RailGroup>
          ) : null}
        </nav>

        <p className={['py-3 text-[11px] text-white/40', expanded ? 'px-5' : 'text-center'].join(' ')}>
          V 1.0.0
        </p>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <MobileBar can={can} signedIn={me.data !== undefined} />

        <header className="sticky top-0 z-header hidden h-[54px] items-center gap-4 border-b border-line bg-surface px-5 md:flex">
          <button
            type="button"
            aria-expanded={expanded}
            aria-label={expanded ? 'Collapse navigation' : 'Expand navigation'}
            onClick={() => setExpanded((v) => !v)}
            className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-sm border border-line text-muted hover:border-muted transition-[color,background-color,border-color,opacity,transform] hover:text-ink"
          >
            <svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
              <path d="M2 4h14M2 9h14M2 14h14" />
            </svg>
          </button>
          <WarwickLogo className="h-6 w-auto" />
          <div className="flex-1" />
          {me.data ? (
            <div className="flex items-center gap-4">
              <div className="hidden text-right lg:block">
                <p className="text-sub font-medium leading-tight text-ink">{me.data.full_name}</p>
                <p className="text-xs leading-tight text-secondary">{me.data.role}</p>
              </div>
              <TextLink to="/account">Sessions</TextLink>
              <form
                action="/api/v1/auth/logout"
                method="post"
                onSubmit={submitSignOut}
              >
                <Button type="submit" variant="secondary" size="xs">
                  Sign out
                </Button>
              </form>
            </div>
          ) : null}
        </header>

        <main ref={mainRef} className="min-w-0 flex-1 bg-surface px-6 pb-24 pt-6 md:px-10 md:pt-8">
          <div className="mx-auto max-w-content">
            {/* While the session loads (or fails non-401) the main area
                says so once, instead of rendering pages that read every
                permission-gated section as absent. */}
            {me.isPending || me.isError ? queryGate(me, 'your session') : <Outlet />}
          </div>
        </main>
      </div>
    </div>
  )
}

// RailItem is one destination in the charcoal rail. Collapsed it is the
// source's icon-only row (52px, white icon, label in the tooltip and the
// accessible name); expanded it gains its label. Active is the source's
// white wash with a white left bar.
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
          'flex h-[52px] shrink-0 items-center gap-3 border-l-4 text-white transition-[color,background-color,border-color,opacity,transform] duration-140',
          expanded ? 'justify-start pl-4 pr-3' : 'justify-center px-0',
          isActive
            ? 'border-white/80 bg-railactive font-semibold'
            : 'border-transparent text-railtxt hover:bg-white/10 hover:text-white active:bg-white/20',
        ].join(' ')
      }
    >
      <span aria-hidden="true" className="flex shrink-0 items-center [&>svg]:h-5 [&>svg]:w-5">
        {icon}
      </span>
      {expanded ? <span className="truncate text-[13px] font-semibold animate-fade-in">{label}</span> : null}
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
    <div className="mt-2">
      {expanded ? (
        <p className="px-5 pb-1 pt-3 text-[11px] font-semibold uppercase tracking-wide text-white/40 animate-fade-in">{label}</p>
      ) : null}
      {children}
    </div>
  )
}

// The one sign-out submit, desktop header and mobile menu alike: post
// the logout, then go to the staff door. A failed post rejects silently
// (the pre-existing desktop behaviour, mirrored unchanged) and the
// person stays where they are.
function submitSignOut(event: React.FormEvent<HTMLFormElement>) {
  event.preventDefault()
  void signOutStaff().then(() => window.location.assign('/login'))
}

// MobileBar is the same destinations as the rail, where a 70px rail would
// leave nothing for content: the institute mark (not a second link —
// Class Attendance below is the bar's one /courses entry), that entry,
// and a Menu disclosure holding every remaining rail destination plus
// Sessions and Sign out, grouped and permission-gated exactly as the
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
      className="sticky top-0 z-header w-full border-b border-line bg-surface md:hidden"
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
        <div id="mobile-nav-menu" className="border-t border-line px-3 pb-4">
          <nav
            aria-label="All destinations"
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

            {can('reward') || can('redemption') ? (
              <MobileGroup label="Rewards">
                {can('reward') ? (
                  <Item to="/rewards" end compact>
                    Rewards
                  </Item>
                ) : null}
                {can('redemption') ? (
                  <Item to="/rewards/redemptions" compact>
                    Redemptions
                  </Item>
                ) : null}
              </MobileGroup>
            ) : null}

            {can('point') ? (
              <MobileGroup label="Points">
                <Item to="/points" compact>
                  Movement
                </Item>
              </MobileGroup>
            ) : null}

            {can('administrator') ? (
              <MobileGroup label="Data">
                <Item to="/admin/migration" compact>
                  Migration & sync
                </Item>
              </MobileGroup>
            ) : null}

            {can('role_permission') || can('administrator') ? (
              <MobileGroup label="Security">
                {can('role_permission') ? (
                  <Item to="/admin/roles" compact>
                    Roles
                  </Item>
                ) : null}
                {can('administrator') ? (
                  <Item to="/admin/audit" compact>
                    Audit
                  </Item>
                ) : null}
                {can('administrator') ? (
                  <Item to="/admin/staff" compact>
                    Staff
                  </Item>
                ) : null}
              </MobileGroup>
            ) : null}

            {signedIn ? (
              <div className="mt-4 border-t border-line pt-3">
                <ul className="list-none [&>li]:list-none">
                  <Item to="/account" compact>
                    Sessions
                  </Item>
                </ul>
                <form action="/api/v1/auth/logout" method="post" onSubmit={submitSignOut} className="px-3 pt-2">
                  <Button type="submit" variant="secondary" size="sm" className="w-full">
                    Sign out
                  </Button>
                </form>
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
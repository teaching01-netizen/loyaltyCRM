import { NavLink, Navigate, Outlet, ScrollRestoration } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { meQuery } from '../shared/api/me'
import type { Permission } from '../shared/api/types'
import { WarwickMark } from '../shared/ui/student'

// The shell is a sidebar. A top bar could hold two destinations; it cannot hold
// the admin surfaces without becoming a menu of six, so the navigation is
// vertical and grouped by what the work is.
//
// The sidebar is a material: one translucent panel that content scrolls beside.
// Active is blue text at weight 500, no fill and no pill.
export function AppShell() {
  const me = useQuery(meQuery)
  const can = (p: Permission) => me.data?.permissions.includes(p) ?? false

  // A signed-out visitor on a staff route belongs at the staff door, not in a
  // shell with no navigation.
  if (me.isError) {
    return <Navigate to="/login" replace />
  }

  return (
    <div className="flex min-h-[100dvh] bg-canvas">
      <ScrollRestoration />
      <aside className="sticky top-0 hidden h-[100dvh] w-[13.5rem] shrink-0 flex-col border-r border-line bg-canvas/80 px-3 pb-4 pt-4 backdrop-blur-xl backdrop-saturate-150 md:flex">
        <div className="flex items-center gap-2 px-1.5 pb-1">
          <WarwickMark className="h-5 w-auto shrink-0" />
          <span className="leading-none">
            <span className="block text-sub font-semibold uppercase tracking-[0.08em] text-ink">
              Warwick
            </span>
            <span className="mt-0.5 block text-[8px] font-medium uppercase tracking-[0.34em] text-muted">
              Institute
            </span>
          </span>
        </div>

        <NavLink
          to="/courses"
          className="mt-2 rounded-md px-3 py-1.5 text-md font-semibold text-ink outline-none"
        >
          Check-in
        </NavLink>

        <nav aria-label="Main" className="mt-6 flex flex-1 flex-col gap-6 overflow-y-auto">
          <Group label="Attendance">
            <Item to="/courses" end icon={<GridIcon />}>
              Courses
            </Item>
          </Group>

          {can('reward') || can('redemption') ? (
            <Group label="Rewards">
              {can('reward') ? (
                <Item to="/rewards" end icon={<GiftIcon />}>
                  Rewards
                </Item>
              ) : null}
              {can('redemption') ? (
                <Item to="/rewards/redemptions" icon={<InboxIcon />}>
                  Redemptions
                </Item>
              ) : null}
            </Group>
          ) : null}

          {can('course') || can('campaign') || can('student') || can('administrator') ? (
            <Group label="Admin">
              {can('course') ? (
                <Item to="/admin/courses" icon={<LayersIcon />}>
                  Courses
                </Item>
              ) : null}
              {can('campaign') ? (
                <Item to="/admin/campaigns" icon={<RuleIcon />}>
                  Campaigns
                </Item>
              ) : null}
              {can('student') ? (
                <Item to="/admin/students" icon={<PeopleIcon />}>
                  Students
                </Item>
              ) : null}
              {can('role_permission') ? (
                <Item to="/admin/roles" icon={<ShieldIcon />}>
                  Roles
                </Item>
              ) : null}
              {can('administrator') ? (
                <Item to="/admin/audit" icon={<RuleIcon />}>
                  Audit
                </Item>
              ) : null}
              {can('administrator') ? (
                <Item to="/admin/staff" icon={<ShieldIcon />}>
                  Staff
                </Item>
              ) : null}
            </Group>
          ) : null}
        </nav>

        {me.data ? <Account fullName={me.data.full_name} csrf={me.data.csrf_token} role={me.data.role} /> : null}
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <MobileBar can={can} />

        <main className="min-w-0 flex-1 px-6 pb-24 pt-6 md:px-10 md:pt-8">
          <div className="mx-auto max-w-[64rem]">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  )
}

// MobileBar is the same destinations as a horizontal strip, where a 13.5rem
// sidebar would leave nothing for the content.
function MobileBar({ can }: { can: (p: Permission) => boolean }) {
  return (
    <header className="sticky top-0 z-20 w-full border-b border-line bg-canvas/80 backdrop-blur-xl backdrop-saturate-150 md:hidden">
      <div className="flex h-12 items-center gap-1 overflow-x-auto px-3">
        <WarwickMark className="mr-1 h-4 w-auto shrink-0" />
        <NavLink to="/courses" className="mr-1 shrink-0 text-sub font-semibold text-ink">
          Check-in
        </NavLink>
        <Item to="/courses" end compact>
          Courses
        </Item>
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
        {can('course') || can('campaign') || can('student') ? (
          <Item to="/admin/courses" compact>
            Admin
          </Item>
        ) : null}
      </div>
    </header>
  )
}

function Group({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <p className="px-3 pb-1.5 text-xs font-medium uppercase tracking-wide text-muted">{label}</p>
      <ul className="flex flex-col gap-0.5">{children}</ul>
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
            'flex items-center gap-2.5 rounded-md text-sub transition-colors duration-140',
            compact ? 'h-8 shrink-0 px-2.5' : 'h-9 px-3',
            isActive ? 'font-medium text-blue' : 'text-body hover:text-ink',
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

function Account({ fullName, role, csrf }: { fullName: string; role: string; csrf: string }) {
  return (
    <div className="mt-4 border-t border-line pt-3">
      <p className="truncate px-3 text-sub font-medium text-ink">{fullName}</p>
      <p className="truncate px-3 text-xs text-muted">{role}</p>
      <a
        href="/account"
        className="mt-1 flex h-8 w-full items-center rounded-md px-3 text-sub text-muted transition-colors duration-140 hover:text-ink"
      >
        Sessions
      </a>
      <form
        action="/api/v1/auth/logout"
        method="post"
        onSubmit={(event) => {
          event.preventDefault()
          fetch('/api/v1/auth/logout', {
            method: 'POST',
            credentials: 'same-origin',
            headers: { 'X-CSRF-Token': csrf },
          }).then(() => window.location.assign('/login'))
        }}
      >
        <button
          type="submit"
          className="mt-1 flex h-8 w-full items-center rounded-md px-3 text-sub text-muted transition-colors duration-140 hover:text-ink"
        >
          Sign out
        </button>
      </form>
    </div>
  )
}

function GridIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <rect x="2" y="2" width="5" height="5" rx="1.2" />
      <rect x="9" y="2" width="5" height="5" rx="1.2" />
      <rect x="2" y="9" width="5" height="5" rx="1.2" />
      <rect x="9" y="9" width="5" height="5" rx="1.2" />
    </svg>
  )
}

function GiftIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <rect x="2" y="6" width="12" height="8" rx="1.2" />
      <path d="M2 9h12M8 6v8" />
      <path d="M8 6S6.8 2.4 5.2 2.8C4 3.1 4 5 5.6 5.4 6.6 5.7 8 6 8 6zM8 6s1.2-3.6 2.8-3.2C12 3.1 12 5 10.4 5.4 9.4 5.7 8 6 8 6z" />
    </svg>
  )
}

function InboxIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <path d="M2 9.5V13a1 1 0 001 1h10a1 1 0 001-1V9.5" />
      <path d="M2 9.5h3.2l.9 1.7h3.8l.9-1.7H14" />
      <path d="M3.4 9.5L5 2.6h6l1.6 6.9" />
    </svg>
  )
}

function LayersIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <path d="M8 2l6 3-6 3-6-3 6-3z" />
      <path d="M2 8l6 3 6-3M2 11l6 3 6-3" />
    </svg>
  )
}

function RuleIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <path d="M3 4h10M3 8h6M3 12h8" />
      <circle cx="12" cy="8" r="1.6" />
    </svg>
  )
}

function PeopleIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <circle cx="6" cy="5.5" r="2.4" />
      <path d="M1.8 13.2c0-2.1 1.9-3.4 4.2-3.4s4.2 1.3 4.2 3.4" />
      <path d="M11 3.4a2.4 2.4 0 010 4.6M12 9.9c1.3.4 2.2 1.5 2.2 3.3" />
    </svg>
  )
}

function ShieldIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4">
      <path d="M8 1.8l5 1.6v4.2c0 3.1-2.1 5.6-5 6.6-2.9-1-5-3.5-5-6.6V3.4l5-1.6z" />
      <path d="M6.1 7.8l1.4 1.4 2.5-2.6" />
    </svg>
  )
}

import '../../styles/student.css'
import warwickMarkUrl from '../../assets/warwick-mark.webp'
import warwickLogoUrl from '../../assets/warwick-logo.webp'
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Link, NavLink, useLocation, useNavigationType } from 'react-router-dom'
import { formatPoints } from '../format'
import { queryClient } from '../../app/query-client'
import { prefetchStudentBag, prefetchStudentCatalogue, prefetchStudentHome } from '../student-data'

// Student-surface primitives, in one module so the pocket surfaces share one
// voice: one column, generous touch targets, quiet surfaces, and a single
// loud number where the design calls for one. Colours come only from the
// theme tokens; no component here invents a hex.

export function StudentShell({
  children,
  tabs = false,
  entry = false,
  footer,
}: {
  children: ReactNode
  tabs?: boolean
  entry?: boolean
  // Rendered after the page-transition wrapper, never inside it: the tab
  // bar must not re-animate (fade/slide/sticky re-stick) on navigation.
  footer?: ReactNode
}) {
  const location = useLocation()
  const navigationType = useNavigationType()
  const mainRef = useRef<HTMLElement>(null)

  // Push navigations land focus on the page heading; back/forward (POP)
  // restores scroll instead and never steals focus.
  useEffect(() => {
    if (navigationType !== 'PUSH') return
    const heading = mainRef.current?.querySelector<HTMLElement>('h1')
    if (heading) {
      heading.tabIndex = -1
      heading.focus({ preventScroll: true })
    }
  }, [location.pathname, navigationType])

  return (
    <main
      ref={mainRef}
      className={[
        'student-ui student-shell mx-auto flex min-h-[100dvh] w-full flex-col',
        entry ? 'student-entry' : '',
        tabs ? 'pb-0' : 'pb-10',
      ].join(' ')}
    >
      {/* No page transition on purpose: tab navigation must paint in
          the tap frame. A sliding/fading wrapper reads as the whole
          screen lagging and shifting, especially in LINE webviews. */}
      <div className="flex flex-1 flex-col">{children}</div>
      {footer}
    </main>
  )
}

// Use the original artwork for the mark and full lockup.
export function WarwickMark({ className = '' }: { className?: string }) {
  return (
    <img
      src={warwickMarkUrl}
      alt=""
      aria-hidden="true"
      draggable={false}
      className={className}
    />
  )
}

// The full lockup: blades + WARWICK INSTITUTE lettering, cropped pixel-exact
// from the same official artwork (640px-wide lossless WebP; largest
// render is ~162px wide). The custom
// lettering is part of the logo identity, so front surfaces use the artwork
// itself; the alt text carries the name for assistive tech. WarwickMark
// (blades only) remains for tight spots like the staff mobile bar.
export function WarwickLogo({ className = '' }: { className?: string }) {
  return (
    <img
      src={warwickLogoUrl}
      alt="Warwick Institute"
      draggable={false}
      className={`warwick-logo ${className}`}
    />
  )
}

export function BrandMark() {
  return <WarwickLogo className="h-8 w-auto" />
}

export function PrimaryButton({
  children,
  pending,
  pendingLabel,
  tone = 'primary',
  ...rest
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  pending?: boolean
  pendingLabel?: string
  // onHero sits on the dark wallet card: a surface fill there, where the
  // default tealdeep fill would nearly vanish against charcoal.
  tone?: 'primary' | 'onHero'
}) {
  return (
    <button
      {...rest}
      disabled={rest.disabled || pending}
      className={[
        'student-primary flex h-pocket-control w-full items-center justify-center gap-2 rounded-xl px-4 text-md font-medium shadow-control transition-[background-color,transform,opacity] duration-140 ease-spring active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 disabled:cursor-not-allowed disabled:opacity-45',
        tone === 'onHero'
          ? 'bg-surface text-ink hover:bg-subtle focus-visible:outline-surface'
          : 'bg-tealdeep text-surface hover:bg-tealdark focus-visible:outline-tealdeep',
      ].join(' ')}
    >
      {pending ? (
        <>
          <Spinner />
          <span>{pendingLabel ?? children}</span>
        </>
      ) : (
        children
      )}
    </button>
  )
}

export function Spinner() {
  return (
    <svg aria-hidden="true" width="18" height="18" viewBox="0 0 18 18" className="animate-spin">
      <circle cx="9" cy="9" r="7.5" fill="none" stroke="currentColor" strokeOpacity="0.25" strokeWidth="2" />
      <path d="M16.5 9a7.5 7.5 0 0 0-7.5-7.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  )
}

// StudentTabs is how a signed-in student moves between their own three places.
// They arrive from a login or a QR, not from a menu, so the navigation has to be
// visible on every one of those pages rather than implied by a link somewhere.
export function StudentTabs({
  bagCount = 0,
  rewardsAccent = false,
}: {
  bagCount?: number
  rewardsAccent?: boolean
} = {}) {
  const { pathname } = useLocation()
  // The course detail is a push screen under the classes tab: the tab stays
  // lit there even though /student itself is not the current path.
  const onCourse = pathname.startsWith('/student/courses/') || pathname.startsWith('/checkin/')
  // Solid bar, no backdrop blur: blurring over scrolling content repaints
  // every frame, which low-end phones feel as scroll jank.
  //
  // The active pill glides between tabs. Measured in CSS (offsetLeft/width
  // of the active link, transform transition on the spring token) rather
  // than motion's layoutId: student.tsx feeds the entry-adjacent pocket
  // frame, and the bundle budget keeps the motion library out of it (the
  // BalanceNumber comment below made the same trade). The move is a
  // transform only, so it composites; the reduced-motion block drops
  // transform from its transition list, so the pill snaps there.
  const listRef = useRef<HTMLUListElement>(null)
  const [pill, setPill] = useState<{ x: number; w: number } | null>(null)
  const [pillReady, setPillReady] = useState(false)
  useLayoutEffect(() => {
    const measure = () => {
      const marked = listRef.current?.querySelector<HTMLElement>('[data-tab-active="true"]')
      const active = marked?.closest('a') ?? marked
      if (active) setPill({ x: active.offsetLeft, w: active.offsetWidth })
    }
    measure()
    window.addEventListener('resize', measure)
    return () => window.removeEventListener('resize', measure)
  }, [pathname])
  useEffect(() => {
    if (!pill) return
    const raf = requestAnimationFrame(() => setPillReady(true))
    return () => cancelAnimationFrame(raf)
  }, [pill])
  return (
    <nav
      aria-label="Student menu"
      className="student-tabs sticky bottom-0 z-tabs mt-auto"
    >
      <ul ref={listRef} className="relative flex items-stretch">
        {pill ? (
          <span
            aria-hidden="true"
            className="student-selection absolute top-0 h-full rounded-full bg-surface"
            style={{
              width: pill.w,
              transform: `translateX(${pill.x}px)`,
              transition: pillReady ? 'transform 240ms cubic-bezier(0.32, 0.72, 0, 1)' : 'none',
            }}
          />
        ) : null}
        <Tab to="/student" end active={onCourse} label="Classes" icon={<GridIcon />} onWarm={() => prefetchStudentHome(queryClient)} />
        <Tab
          to="/student/rewards"
          label="Rewards"
          icon={<GiftIcon />}
          onWarm={() => prefetchStudentCatalogue(queryClient)}
          badge={rewardsAccent ? 'dot' : undefined}
        />
        <Tab
          to="/student/bag"
          label="Bag"
          icon={<BagIcon />}
          onWarm={() => prefetchStudentBag(queryClient)}
          badge={bagCount > 0 ? bagCount : undefined}
          badgeText={bagCount > 0 ? ', ' + bagCount + ' awaiting pickup' : undefined}
        />
      </ul>
    </nav>
  )
}
function Tab({
  to,
  end,
  label,
  icon,
  active,
  onWarm,
  badge,
  badgeText,
}: {
  to: string
  end?: boolean
  label: string
  icon: ReactNode
  badge?: number | 'dot'
  badgeText?: string
  // Force-lit override only: the course detail lights the classes tab
  // while NavLink's own matching (and aria-current) stays path-truthful.
  // Absent or false follows NavLink matching — passing false must never
  // turn a matched route dark (that is how /student lost its pill).
  active?: boolean
  // Warm this tab's query on pointer-down/focus, before the tap lands.
  onWarm?: () => void
}) {
  return (
    <li className="flex-1">
      <NavLink
        to={to}
        end={end}
        onPointerDown={onWarm}
        onFocus={onWarm}
        className={({ isActive }) => {
          const eff = active || isActive
          return [
            'student-tab relative flex flex-col items-center justify-center gap-0.5 rounded-full transition-colors duration-140',
            eff ? 'font-medium text-tealdeep' : 'text-secondary hover:text-body',
          ].join(' ')
        }}
      >
        {({ isActive }) => {
          const eff = active || isActive
          return (
          <span data-tab-active={eff || undefined} className="flex flex-col items-center justify-center gap-0.5">
            <span aria-hidden="true" className="relative">
              {icon}
              {badge === 'dot' ? (
                <span className="absolute -right-1.5 -top-0.5 h-2 w-2 rounded-full bg-tealdeep" />
              ) : typeof badge === 'number' ? (
                <span key={badge} className="animate-badge-pop absolute -right-2.5 -top-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-tealdeep px-1 text-xs font-semibold leading-none text-surface">
                  {badge}
                </span>
              ) : null}
            </span>
            <span className="relative">
              {label}
              {badgeText ? <span className="sr-only">{badgeText}</span> : null}
            </span>
          </span>
          )
        }}
      </NavLink>
    </li>
  )
}

// Student tab glyphs: one stroke weight family, round caps, currentColor
// throughout so tint follows context. Decorative: the adjacent label
// carries the meaning.
function GridIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round">
      <rect x="3" y="3" width="5.6" height="5.6" rx="1.4" />
      <rect x="11.4" y="3" width="5.6" height="5.6" rx="1.4" />
      <rect x="3" y="11.4" width="5.6" height="5.6" rx="1.4" />
      <rect x="11.4" y="11.4" width="5.6" height="5.6" rx="1.4" />
    </svg>
  )
}

export function GiftIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <rect x="3" y="7.5" width="14" height="9.5" rx="1.6" />
      <path d="M3 11h14M10 7.5V17" />
      <path d="M10 7.5S8.5 3 6.4 3.5C4.9 3.9 5 6.4 6.9 6.9 8.2 7.3 10 7.5 10 7.5ZM10 7.5s1.5-4.5 3.6-4C15.1 3.9 15 6.4 13.1 6.9 11.8 7.3 10 7.5 10 7.5Z" />
    </svg>
  )
}

export function BagIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4.5 6.5h11l-1 11h-9l-1-11Z" />
      <path d="M7.3 8V5.4a2.7 2.7 0 0 1 5.4 0V8" />
    </svg>
  )
}

export function QuietLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link
      to={to}
      className="inline-flex min-h-touch items-center gap-1.5 rounded-md text-base text-secondary transition-colors duration-140 hover:text-ink"
    >
      {children}
    </Link>
  )
}

export function BackIcon() {
  return (
    <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M10 3 5 8l5 5" />
    </svg>
  )
}

export function ErrorBanner({ message }: { message: string }) {
  return (
    <p role="alert" className="flex items-start gap-2.5 rounded-lg bg-redsoft px-3.5 py-3 text-base leading-relaxed text-red">
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 18 18" className="mt-0.5 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round"><circle cx="9" cy="9" r="7.5" /><path d="M9 5.5v4M9 12.5v.01" /></svg>
      <span>{message}</span>
    </p>
  )
}

export function Field({
  label,
  helper,
  id,
  left,
  ...rest
}: React.InputHTMLAttributes<HTMLInputElement> & {
  label: string
  helper?: string
  left?: ReactNode
}) {
  return (
    <div>
      <label htmlFor={id} className="mb-2 block text-base font-medium text-ink">
        {label}
      </label>
      <div className="student-field relative">
        {left ? (
          <span aria-hidden="true" className="pointer-events-none absolute left-3.5 top-1/2 -translate-y-1/2 text-secondary">
            {left}
          </span>
        ) : null}
        <input
          id={id}
          aria-describedby={helper && id ? id + '-hint' : undefined}
          {...rest}
          className={[
            'num h-pocket-control w-full rounded-xl border border-line bg-surface text-md text-ink shadow-control outline-none transition-[border-color,box-shadow] duration-140 placeholder:text-secondary/70 focus:border-tealdeep focus:ring-2 focus:ring-tealdeep',
            left ? 'pl-11 pr-3.5' : 'px-3.5',
          ].join(' ')}
        />
      </div>
      {helper ? (
        <p id={id ? id + '-hint' : undefined} className="mt-2 text-sub leading-relaxed text-secondary">
          {helper}
        </p>
      ) : null}
    </div>
  )
}

export function StudentNumberField({ id, digits, onDigits, login = false }: {
  id: string; digits: string; onDigits: (value: string) => void; login?: boolean
}) {
  const [touched, setTouched] = useState(false)
  const invalid = touched && !/^[0-9]{6}$/.test(digits)
  return (
    <Field
      id={id} label="Student number" name="wcode" inputMode="numeric"
      autoComplete={login ? 'username' : 'off'} spellCheck={false}
      required pattern="[0-9]{6}" placeholder="000000"
      value={digits} aria-invalid={invalid || undefined}
      onBlur={() => setTouched(true)}
      onChange={event => onDigits(event.target.value.trim().replace(/^w/i, ''))}
      helper={invalid ? 'Use exactly six digits after W.' : 'Enter the six digits after W on your student card.'}
      left={<strong className="font-mono text-ink">W</strong>}
    />
  )
}

export function UserIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
      <circle cx="9" cy="6" r="3" />
      <path d="M3.5 15.5c.8-2.8 2.9-4.2 5.5-4.2s4.7 1.4 5.5 4.2" />
    </svg>
  )
}

export function PhoneIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <path d="M3 2.5h3l1.5 4L5.8 8.2a10.5 10.5 0 0 0 4 4l1.7-1.7 4 1.5v3c0 .6-.4 1-1 1A13.5 13.5 0 0 1 2 3.5c0-.6.4-1 1-1Z" />
    </svg>
  )
}

export function QrIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
      <rect x="2.5" y="2.5" width="5" height="5" rx="1" />
      <rect x="10.5" y="2.5" width="5" height="5" rx="1" />
      <rect x="2.5" y="10.5" width="5" height="5" rx="1" />
      <path d="M10.5 10.5h2v2h-2zM15.5 10.5v.01M10.5 15.5v.01M13.5 13.5h2v2h-2z" />
    </svg>
  )
}

export function CameraIcon() {
  return (
    <svg aria-hidden="true" width="18" height="18" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <rect x="2" y="5" width="14" height="10.5" rx="2" />
      <path d="M6.5 5 7.8 3h2.4L11.5 5" />
      <circle cx="9" cy="10.25" r="2.6" />
    </svg>
  )
}




// Spot illustrations for empty states and the front door: single-weight line
// art in the icon family's grammar, ink/grey work with exactly one teal
// accent per piece. Decorative by role -- the adjacent text carries the
// meaning, so each is aria-hidden. Fixed intrinsic boxes: no layout shift.
export function CalendarSpot({ className = '' }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 112 96" fill="none" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" className={className}>
      <path d="M44 14v14M68 14v14" className="stroke-ink" />
      <rect x="30" y="24" width="52" height="50" rx="7" className="stroke-ink" />
      <path d="M30 40h52" className="stroke-ink" />
      <path d="M40 52h6M52 52h6M40 61h6" className="stroke-muted" />
      <circle cx="69" cy="63" r="11" className="stroke-teal" />
      <path d="M69 63v-6M69 63h5" className="stroke-teal" />
    </svg>
  )
}

export function GiftSpot({ className = '' }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 112 96" fill="none" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" className={className}>
      <circle cx="48" cy="30" r="7" className="stroke-ink" />
      <circle cx="64" cy="30" r="7" className="stroke-ink" />
      <circle cx="56" cy="34" r="3" className="fill-teal stroke-none" />
      <rect x="30" y="40" width="52" height="13" rx="4" className="stroke-ink" />
      <path d="M35 53h42v27a4 4 0 0 1-4 4H39a4 4 0 0 1-4-4V53Z" className="stroke-ink" />
      <path d="M56 40v44" className="stroke-teal" />
    </svg>
  )
}

export function BagSpot({ className = '' }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 112 96" fill="none" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" className={className}>
      <path d="M46 40V32a10 10 0 0 1 20 0v8" className="stroke-ink" />
      <path d="M32 40h48l-3.5 42a6 6 0 0 1-6 5.5h-29a6 6 0 0 1-6-5.5L32 40Z" className="stroke-ink" />
      <path d="M52 58h9l-3.5 16h-9L52 58Z" className="fill-teal stroke-none" />
    </svg>
  )
}

// Fine engraved lines tie the entry pass to the signed-in points card.
// Vary the curvature of each line so the bundle twists across the surface.
export function PassLines() {
  return (
    <svg className="pass-lines" aria-hidden="true" viewBox="0 0 400 200" preserveAspectRatio="none" fill="none" stroke="currentColor" strokeWidth="0.7">
      {Array.from({ length: 36 }, (_, i) => (
        <path key={i} d={`M-10 ${100+i*4} C130 ${260+i*2} 260 ${-74+i*8} 420 ${20+i*3}`} />
      ))}
    </svg>
  )
}

export function LandingSpot() {
  return (
    <div aria-hidden="true" className="pass-art">
      <div className="pass-back" />
      <div className="pass-face">
        <PassLines />
        <WarwickLogo className="pass-emblem" />
        <span className="pass-title">Student Pass</span>
      </div>
      <div className="pass-scanner">
        <svg aria-hidden="true" viewBox="0 0 64 64" fill="none" stroke="currentColor" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round">
          <path d="M5 18v-6a7 7 0 0 1 7-7h6m28 0h6a7 7 0 0 1 7 7v6m0 28v6a7 7 0 0 1-7 7h-6m-28 0h-6a7 7 0 0 1-7-7v-6"/>
          <path d="M18 18h10v10H18zM36 18h10v10H36zM18 36h10v10H18zM36 36h2v2h-2zM46 36v.1M36 46v.1M44 44h2v2h-2z"/>
        </svg>
      </div>
    </div>
  )
}

export function LivePill() {
  return (
    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-tealsoft px-2.5 py-1 text-sub font-medium text-tealdeep">
      <span aria-hidden="true" className="relative flex h-2 w-2 rounded-full bg-teal" />
      Live
    </span>
  )
}

export function CheckBadge({ size = 48 }: { size?: number }) {
  return (
    <span aria-hidden="true" className="student-check flex shrink-0 items-center justify-center rounded-full bg-tealdeep" style={{ width: size, height: size }}>
      <svg width={size * 0.45} height={size * 0.45} viewBox="0 0 20 16" fill="none" stroke="var(--color-surface)" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round">
        <path d="M2 8.5 7.5 14 18 2" />
      </svg>
    </span>
  )
}

export function Avatar({ name, size = 44 }: { name: string; size?: number }) {
  const initials = name.trim().slice(0, 2).toUpperCase() || '?'
  return (
    <span
      aria-hidden="true"
      className="flex shrink-0 items-center justify-center rounded-full bg-subtle text-base font-semibold text-ink ring-1 ring-line"
      style={{ width: size, height: size }}
    >
      {initials}
    </span>
  )
}

export function Skeleton({ className = '' }: { className?: string }) {
  return <div aria-hidden="true" className={`animate-pulse rounded-md bg-subtle ${className}`} />
}

export function ProgressBar({ value, max, label, onDark = false }: { value: number; max: number; label?: string; onDark?: boolean }) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0
  return (
    <div>
      <div
        role="progressbar"
        aria-valuenow={Math.round(pct)}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-label={label}
        className={`h-1.5 w-full overflow-hidden rounded-full ${onDark ? 'bg-white/25' : 'bg-subtle'}`}
      >
        <div className={`h-full w-full origin-left rounded-full transition-transform duration-300 ease-spring ${onDark ? 'bg-white' : 'bg-tealdeep'}`} style={{ transform: `scaleX(${pct / 100})` }} />
      </div>
    </div>
  )
}

// Compact balance shared by the student headers. The emblem is decorative.
export function WarwickPoints({ value }: { value: number }) {
  return (
    <span className="warwick-points" aria-live="polite" aria-atomic="true">
      <span className="points-medallion" aria-hidden="true">
        <WarwickMark className="points-mark" />
        <span key={value} className="points-reflection" />
      </span>
      <span className="points-readout">
        <BalanceNumber value={value} />{' '}
        <span className="points-caption">Warwick Points</span>
      </span>
    </span>
  )
}

export function BalanceNumber({ value }: { value: number }) {
  // CSS swap animation (animate-balance-in): the key remounts the span
  // on value change, so the enter rise replays. This used to be motion's
  // AnimatePresence popLayout exit -- dropping it keeps the motion
  // library out of the entry chunk; reduced motion collapses the
  // keyframes via the theme.css media block.
  return (
    <span className="inline-flex overflow-hidden align-bottom tabular-nums">
      <span key={value} className="animate-balance-in">
        {formatPoints(value)}
      </span>
    </span>
  )
}

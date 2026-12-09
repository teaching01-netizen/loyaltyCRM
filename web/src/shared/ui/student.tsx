import warwickMarkUrl from '../../assets/warwick-mark.png'
import warwickLogoUrl from '../../assets/warwick-logo.png'
import { useEffect, useRef, type ReactNode } from 'react'
import { Link, NavLink, useLocation, useNavigationType } from 'react-router-dom'
import * as Dialog from '@radix-ui/react-dialog'
import { AnimatePresence, motion } from 'motion/react'
import { formatPoints } from '../format'

// Student-surface primitives, in one module so the pocket surfaces share one
// voice: one column, generous touch targets, quiet surfaces, and a single
// loud number where the design calls for one. Colours come only from the
// theme tokens; no component here invents a hex.

// StudentShell is the pocket page. With a bottom bar, the shell gives up its
// own bottom padding: the bar must sit on the viewport edge so its
// safe-area padding and background cover the home-indicator strip. A padded
// shell under a sticky bar leaves a canvas gap and floats the bar 40px up.
export function StudentShell({ children, tabs = false }: { children: ReactNode; tabs?: boolean }) {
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
        'mx-auto flex min-h-[100dvh] w-full max-w-[26rem] flex-col bg-canvas px-5 pt-8 [padding-top:max(2rem,env(safe-area-inset-top))]',
        tabs ? 'pb-0' : 'pb-10',
      ].join(' ')}
    >
      <motion.div
        key={location.pathname}
        initial={{ opacity: 0, y: 4 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: 'easeOut' }}
        className="flex flex-1 flex-col"
      >
        {children}
      </motion.div>
    </main>
  )
}

// The Warwick mark: the four house blades (two grey, teal, red) cropped
// pixel-exact from the official logo artwork — gradient fades, top-left
// notches, pointed tips and all. A redraw was tried first and read as a
// different logo at arm's length, so the mark is the artwork itself (600px
// master, transparent); the wordmark beside it is WarwickLogo below.
// The accent and danger tokens are the brand teal/red shades (see
// theme.css); the favicon/touch icon are derived from this same crop.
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
// from the same official artwork (1200px master, transparent). The custom
// lettering is part of the logo identity, so front surfaces use the artwork
// itself; the alt text carries the name for assistive tech. WarwickMark
// (blades only) remains for tight spots like the staff mobile bar.
export function WarwickLogo({ className = '' }: { className?: string }) {
  return (
    <img
      src={warwickLogoUrl}
      alt="Warwick Institute"
      draggable={false}
      className={className}
    />
  )
}

export function BrandMark() {
  return <WarwickLogo className="h-10 w-auto" />
}

export function PrimaryButton({
  children,
  pending,
  pendingLabel,
  ...rest
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  pending?: boolean
  pendingLabel?: string
}) {
  return (
    <button
      {...rest}
      disabled={rest.disabled || pending}
      className="flex h-[52px] w-full items-center justify-center gap-2 rounded-xl bg-tealdeep px-4 text-base font-medium text-surface shadow-[0_1px_2px_rgb(0_0_0/0.08)] transition-[background-color,transform,opacity] duration-140 ease-spring hover:bg-tealdark focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-tealdeep disabled:cursor-not-allowed disabled:opacity-45"
    >
      {pending ? (
        <>
          <Spinner />
          <span lang="th">{pendingLabel ?? children}</span>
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
export function StudentTabs() {
  const { pathname } = useLocation()
  // The course detail is a push screen under the classes tab: the tab stays
  // lit there even though /student itself is not the current path.
  const onCourse = pathname.startsWith('/student/courses/')
  return (
    <nav
      aria-label="เมนูนักเรียน"
      className="sticky bottom-0 z-10 -mx-5 mt-auto border-t border-line bg-canvas/95 px-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-1.5 shadow-[0_-1px_0_rgb(0_0_0/0.02)] backdrop-blur-xl backdrop-saturate-150"
    >
      <ul className="flex items-stretch">
        <Tab to="/student" end active={onCourse} label="คลาส" icon={<GridIcon />} />
        <Tab to="/student/rewards" label="รางวัล" icon={<GiftIcon />} />
        <Tab to="/student/bag" label="กระเป๋า" icon={<BagIcon />} />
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
}: {
  to: string
  end?: boolean
  label: string
  icon: ReactNode
  // Visual override only: the course detail lights the classes tab while
  // NavLink's own matching (and aria-current) stays path-truthful.
  active?: boolean
}) {
  return (
    <li className="flex-1">
      <NavLink
        to={to}
        end={end}
        className={({ isActive }) => {
          const eff = active ?? isActive
          return [
            'relative flex h-12 flex-col items-center justify-center gap-0.5 rounded-lg text-sub transition-colors duration-140',
            eff ? 'font-medium text-ink' : 'text-muted hover:text-body',
          ].join(' ')
        }}
      >
        {({ isActive }) => {
          const eff = active ?? isActive
          return (
          <>
            {eff ? (
              <motion.span
                layoutId="student-tab-pill"
                aria-hidden="true"
                className="absolute inset-0 rounded-lg bg-subtle"
                transition={{ type: 'spring', stiffness: 420, damping: 36 }}
              />
            ) : null}
            <span aria-hidden="true" className="relative">
              {icon}
            </span>
            <span lang="th" className="relative">
              {label}
            </span>
          </>
          )
        }}
      </NavLink>
    </li>
  )
}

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

function GiftIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <rect x="3" y="7.5" width="14" height="9.5" rx="1.6" />
      <path d="M3 11h14M10 7.5V17" />
      <path d="M10 7.5S8.5 3 6.4 3.5C4.9 3.9 5 6.4 6.9 6.9 8.2 7.3 10 7.5 10 7.5ZM10 7.5s1.5-4.5 3.6-4C15.1 3.9 15 6.4 13.1 6.9 11.8 7.3 10 7.5 10 7.5Z" />
    </svg>
  )
}

function BagIcon() {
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
      className="inline-flex min-h-[44px] items-center gap-1.5 rounded-md text-base text-muted transition-colors duration-140 hover:text-ink"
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
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 18 18" className="mt-0.5 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round">
        <circle cx="9" cy="9" r="7.5" />
        <path d="M9 5.5v4M9 12.5v.01" />
      </svg>
      <span lang="th">{message}</span>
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
      <label htmlFor={id} lang="th" className="mb-2 block text-base font-medium text-ink">
        {label}
      </label>
      <div className="relative">
        {left ? (
          <span aria-hidden="true" className="pointer-events-none absolute left-3.5 top-1/2 -translate-y-1/2 text-muted">
            {left}
          </span>
        ) : null}
        <input
          id={id}
          {...rest}
          className={[
            'num h-[52px] w-full rounded-xl border border-line bg-surface text-md text-ink shadow-[0_1px_2px_rgb(0_0_0/0.04)] outline-none transition-[border-color,box-shadow] duration-140 placeholder:text-muted/70 focus:border-tealdeep focus:ring-4 focus:ring-tealsoft',
            left ? 'pl-11 pr-3.5' : 'px-3.5',
          ].join(' ')}
        />
      </div>
      {helper ? (
        <p lang="th" className="mt-2 text-sub leading-relaxed text-muted">
          {helper}
        </p>
      ) : null}
    </div>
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
// accent per piece. Decorative by role — the adjacent text carries the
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

// The front-door scene: a phone framing a QR code, with the teal check-in
// pill waiting below it. QR modules are finder-pattern sized — the classic
// three-corner squares that read as "QR code" at a glance instead of
// shrinking into blobs. One authored moment on the public landing;
// everywhere else stays quiet.
export function LandingSpot({ className = '' }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 220 160" fill="none" strokeWidth="3.5" strokeLinecap="round" strokeLinejoin="round" className={className}>
      <rect x="71" y="14" width="78" height="132" rx="13" className="stroke-ink" />
      <path d="M102 28h16" className="stroke-muted" />
      <path d="M101 136h18" className="stroke-muted" />
      <rect x="91" y="47" width="16" height="16" strokeWidth="3" className="stroke-ink" />
      <rect x="96" y="52" width="6" height="6" className="fill-ink stroke-none" />
      <rect x="113" y="47" width="16" height="16" strokeWidth="3" className="stroke-ink" />
      <rect x="118" y="52" width="6" height="6" className="fill-ink stroke-none" />
      <rect x="91" y="67" width="16" height="16" strokeWidth="3" className="stroke-ink" />
      <rect x="96" y="72" width="6" height="6" className="fill-ink stroke-none" />
      <rect x="114" y="68" width="7" height="7" className="fill-ink stroke-none" />
      <rect x="122" y="77" width="7" height="7" className="fill-ink stroke-none" />
      <rect x="95" y="106" width="30" height="10" rx="5" className="fill-teal stroke-none" />
    </svg>
  )
}

export function LivePill() {
  return (
    <span lang="th" className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-tealsoft px-2.5 py-1 text-sub font-medium text-tealdeep">
      <span aria-hidden="true" className="relative flex h-2 w-2 rounded-full bg-teal" />
      กำลังเปิด
    </span>
  )
}

export function CheckBadge({ size = 48 }: { size?: number }) {
  return (
    <span
      aria-hidden="true"
      className="flex shrink-0 items-center justify-center rounded-full bg-tealdeep"
      style={{ width: size, height: size }}
    >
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

// Sheet is a bottom sheet over a dimmed page: Radix owns the focus trap,
// Escape and focus restore; Motion owns the rise. The pattern matches the
// staff redemption sheet in routes/redemptions.tsx, sized for the pocket.
export function Sheet({
  open,
  onOpenChange,
  title,
  trigger,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  trigger?: ReactNode
  children: ReactNode
}) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      {trigger ? <Dialog.Trigger asChild>{trigger}</Dialog.Trigger> : null}
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-ink/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto max-w-[26rem] rounded-t-3xl bg-surface p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-xl focus:outline-none">
          <Dialog.Title className="sr-only">{title}</Dialog.Title>
          <div aria-hidden="true" className="mx-auto mb-4 h-1 w-9 rounded-full bg-line" />
          <motion.div
            initial={{ y: 32, opacity: 0 }}
            animate={{ y: 0, opacity: 1 }}
            transition={{ type: 'spring', stiffness: 380, damping: 38 }}
          >
            {children}
          </motion.div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

export function Skeleton({ className = '' }: { className?: string }) {
  return <div aria-hidden="true" className={`animate-pulse rounded-md bg-subtle ${className}`} />
}

export function ProgressBar({ value, max, label }: { value: number; max: number; label?: string }) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0
  return (
    <div>
      <div
        role="progressbar"
        aria-valuenow={Math.round(pct)}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-label={label}
        className="h-1.5 w-full overflow-hidden rounded-full bg-subtle"
      >
        <div className="h-full rounded-full bg-teal transition-[width] duration-300 ease-spring" style={{ width: `${pct}%` }} />
      </div>
    </div>
  )
}

// BalanceNumber crossfades when the value moves — a quiet acknowledge that
// the money changed, without counting (counting would imply a precision
// the optimistic state does not have yet). The arrival number in
// checkin.tsx is the one counted exception.
export function BalanceNumber({ value }: { value: number }) {
  return (
    <span className="num inline-flex overflow-hidden align-baseline">
      <AnimatePresence mode="popLayout" initial={false}>
        <motion.span
          key={value}
          initial={{ y: 10, opacity: 0 }}
          animate={{ y: 0, opacity: 1 }}
          exit={{ y: -10, opacity: 0 }}
          transition={{ duration: 0.16, ease: 'easeOut' }}
        >
          {formatPoints(value)}
        </motion.span>
      </AnimatePresence>
    </span>
  )
}

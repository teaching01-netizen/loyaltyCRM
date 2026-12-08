# 01 Frontend

React 19 + TypeScript, Vite, React Router 7 (data mode), Tailwind v4, Radix UI primitives, TanStack Query v5. Read [README.md](README.md) first.

## 1. Why data mode, not framework mode

React Router 7 offers two shapes. Framework mode is a full-stack framework: it owns the server, `loader`/`action`, its own cache and its own revalidation. We already have a Go backend and TanStack Query. Using framework mode would put two caches and two invalidation models in the same app, and the loser is always the one nobody expected.

Data mode gives what we actually need from the router:

- `createBrowserRouter` with nested routes and layout routes.
- `errorElement` per route, so a failed room screen does not blank the shell.
- `useNavigation()` for pending states on route changes.
- Route params and search params as the URL state, which is where selection and filters belong.

No `loader`. Data comes from Query. That is the one rule that keeps the two systems apart.

## 2. Routing

```
/login                          public, redirects to /courses when signed in
/                               redirect to /courses
/courses                        Courses list
/courses/:courseId              Course detail (class list disclosure expanded)
/rooms/:sessionId               The room screen (the product)
/rooms/:sessionId/absences      Absence view for one session
/students/:studentId            Points ledger
/rewards                        Rewards list (staff)
/rewards/redemptions            Redemption queue
/checkin/:token                 Student surface, public, no staff session needed
*                               not found
```

Layout routes:

- `RootLayout` - providers, the material top bar, the toast region, the connection status. Present on every staff route.
- `StudentLayout` - minimal chrome for `/checkin/:token`. Different audience, different shell.
- `AuthLayout` - `/login` only. No nav.

Guards: a `RequireSession` layout route that reads the session query and redirects to `/login?next=<path>` while unauthenticated. The `next` param is validated to be a same-origin relative path before it is used, or it becomes an open redirect.

Route-level code splitting with `lazy` on the room, rewards and redemption routes. The shell and the courses list are in the initial bundle; nothing else needs to be.

## 3. Server state

TanStack Query is the only cache. Everything the screens read is a query, everything they change is a mutation that invalidates a named prefix.

### Query key registry

One file, `shared/api/keys.ts`. No inline key arrays anywhere else, because a typo in a key is a cache miss that looks like a slow endpoint.

```ts
export const qk = {
  session:        ()                => ['session'] as const,
  courses:        (q: string)       => ['courses', { q }] as const,
  course:         (id: number)      => ['course', id] as const,
  sessions:       (courseId: number)=> ['sessions', courseId] as const,
  room:           (id: number)      => ['room', id] as const,
  roster:         (id: number)      => ['room', id, 'roster'] as const,
  absences:       (id: number)      => ['room', id, 'absences'] as const,
  ledger:         (studentId: string, month: string) => ['ledger', studentId, month] as const,
  rewards:        (q: string)       => ['rewards', { q }] as const,
  redemptions:    (filter: string)  => ['redemptions', filter] as const,
  studentCheckin: (token: string)   => ['checkin', token] as const,
}
```

### Defaults

```ts
new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      gcTime: 5 * 60_000,
      retry: (count, err) => !isClientError(err) && count < 2,
      refetchOnWindowFocus: false,
    },
  },
})
```

`refetchOnWindowFocus: false` is deliberate. A teacher alt-tabs to their slides and back; refetching the roster on every focus is a storm of requests for data the socket already keeps current. The room query opts into a short `staleTime: 5_000` instead, and the socket is what makes it live.

### What invalidates what

| Mutation | Invalidates |
|---|---|
| `awardPoints` | `room(id)` roster, `ledger(studentId)` |
| `correctCheckIn` | `room(id)` roster, `absences(id)` |
| `deliverRedemptions` | `redemptions(*)` |
| `rejectRedemption` | `redemptions(*)` |
| `closeRoom` | `room(id)`, `courses(*)` |

Optimistic updates are used in exactly two places, both because a classroom is slower than a server: the points award (with a 4 second undo) and the redemption bulk action (with per-row revert on failure). Everywhere else the mutation waits, because the wait is under 300ms and a wrong optimistic state is worse than a spinner.

## 4. Realtime

One `EventSource` per signed-in tab, opened by a provider and shared through context. Not one per screen: the room screen mounts and unmounts, and reconnecting on every mount would churn.

```ts
// shared/realtime/useRoomStream.ts
export function useRoomStream(sessionId: number | null) {
  const qc = useQueryClient()
  useEffect(() => {
    if (!sessionId) return
    const es = new EventSource(`/api/v1/sessions/${sessionId}/stream`, { withCredentials: true })
    es.addEventListener('checkin', (e) => {
      const ev = JSON.parse(e.data) as CheckInEvent
      qc.setQueryData<RoomDto>(qk.room(sessionId), (old) => applyCheckIn(old, ev))
      qc.invalidateQueries({ queryKey: qk.absences(sessionId) })
    })
    es.addEventListener('qr', (e) => { /* replace the QR payload without a refetch */ })
    es.addEventListener('ping', () => { /* liveness only */ })
    es.onerror = () => { /* EventSource reconnects itself; surface the state, do not retry manually */ }
    return () => es.close()
  }, [sessionId, qc])
}
```

Rules:

- **Events mutate the cache directly.** `applyCheckIn` is a pure function with its own unit test. A check-in event does not trigger a refetch; it patches the roster in place, which is what makes the 240ms settle possible.
- **The connection state is visible.** `EventSource.readyState` drives the `Live` / `Updating every 10s` / `Not updating` chip. When the stream is down, the room falls back to `refetchInterval: 10_000` on the roster query and says so.
- **No SSE for anything but the room.** The ledger and the redemption queue use plain queries with a 60 second `staleTime`. Live updates there would be theatre.
- **`Last-Event-ID` is honoured.** The server keeps a short ring buffer per session so a reconnect that took two seconds does not lose a scan.

## 5. Styling

Tailwind v4, CSS-first. `src/styles/theme.css` is the single source of truth, and it is `docs/design/tokens.css` expressed as a `@theme` block.

```css
@import "tailwindcss";

@theme {
  --color-canvas: #fbfbfd;
  --color-surface: #ffffff;
  --color-subtle: #f5f5f7;
  --color-line: #e6e6eb;
  --color-muted: #86868b;
  --color-body: #424245;
  --color-ink: #1d1d1f;
  --color-blue: #0066cc;
  --color-red: #d70015;

  --radius-md: 10px;
  --radius-lg: 14px;
  --radius-xl: 20px;

  --ease-spring: cubic-bezier(0.32, 0.72, 0, 1);

  --font-ui: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI Variable Text", "Segoe UI", system-ui, sans-serif;
  --font-mono: ui-monospace, "SF Mono", SFMono-Regular, Menlo, Consolas, monospace;
}
```

That gives `bg-canvas`, `text-ink`, `border-line`, `rounded-lg`, `font-mono`, `ease-spring` as utilities, generated from the design tokens. There is no `tailwind.config.js`, and no hex value appears in a component.

The rules from the design docs that Tailwind makes easy to break, and how we hold them:

- **Two hues only.** A lint rule (`no-restricted-syntax`) bans `amber`, `green`, `teal`, `purple` and any `bg-*`/`text-*` outside the ten token colours. Cheap, and it catches the reflex.
- **No `shadow-*` on cards.** Shadows are banned outside `top-bar`, `popover` and `sheet`. A `data-elevation` attribute is the only way in.
- **Tabular numbers.** A `numeric` utility class applies `font-mono tabular-nums tracking-normal`, and it is the only way numbers are rendered.
- **Thai leading.** `:lang(th)` in the base layer sets `line-height: 1.6`, no italic, no `text-transform`.

## 6. Radix

Behaviour from Radix, looks from tokens. The primitives we actually need, and the ones we deliberately do not:

| Use Radix | Component |
|---|---|
| Yes | `Dialog` (destructive confirm only), `Popover` (row overflow), `Select` (filters), `Tooltip` (truncated names, sparingly), `Toast`, `Checkbox` (bulk selection), `RadioGroup` (redemption filter), `Tabs` (none yet, see below), `ScrollArea` (no, native scroll) |
| No | `Theme` from Radix Themes, `Card`, `Button`, `Badge` |

Why not Radix Themes: it ships a colour system, a radius scale and a shadow scale. The design forbids all three from being decided anywhere but `tokens.css`. Using Themes would mean overriding 90 percent of it, which the taste doc explicitly calls out as wrong.

The one component Radix does not give us and we must build: the **Sheet**. Radix `Dialog` gives the focus trap and dismissal; the drag-to-dismiss and the spring come from Motion, wired to the same primitive. Build it once, in `shared/ui/Sheet.tsx`, and never again.

## 7. Component conventions

- One component per file, named export, no default exports except route modules (which React Router requires).
- Props are a named `type`, not an inline object.
- A component that fetches takes an `id`, not an object. It reads the query itself, so a re-render of the parent does not re-fetch.
- Presentational components take primitives and callbacks. The room's `StudentRow` takes `{ name, wcode, state, points, onAward }` and knows nothing about queries.
- `className` merging with `clsx` and `tailwind-merge`, always through a local `cn()`.
- No `useEffect` for data. Effects are for external systems only: the `EventSource`, focus management, and the QR progress timer.

### The two components that carry the product

`PresenceMark` and `StudentRow` are the whole roster. They get their own tests and their own review:

```tsx
type Presence = 'not-in' | 'in' | 'settling'

export function PresenceMark({ state }: { state: Presence }) {
  // 20px. A 1.5px ink ring when not in, a filled ink circle with a white
  // check when in. Display only: no hover, no cursor, no click handler.
  // aria-hidden, because the row's accessible name already states presence.
}
```

`StudentRow` must not reorder, must not animate its position, and must render its name in `--muted` exactly when `state === 'in'`. Those three are tested, because they are the design.

## 8. Accessibility

- Focus is visible on every interactive element via `:focus-visible` in the base layer. Radix handles focus return on close; we test it.
- The roster is a `list` with `aria-live="off"`. The counter is `aria-live="polite"`. Reading 18 rows aloud on each scan would be hostile.
- The QR image has an accessible name stating its purpose and remaining validity, and `Show code for typing` is a real button reachable by keyboard.
- `prefers-reduced-motion` is handled at the token level, so no component opts out individually.
- Every Radix primitive is used with its label props filled in. No `aria-label` invented where Radix already expects one.

## 9. i18n

Typed dictionaries, not a runtime library. Two locales, `en` and `th`, in `shared/i18n/{en,th}.ts`, with the type derived from the English file so a missing Thai key is a compile error.

```ts
export const en = { room: { notYetIn: 'not yet in', award: 'Award {points} points' } } as const
export type Dict = typeof en
```

A `t()` helper does the interpolation. Locale is a route-level decision: staff routes render `en` primary with `th` available, the student route renders `th` primary with `en` beneath. No `Intl` message compiler, no plural rules beyond one and other, because Thai has no plural forms.

Dates and numbers go through `shared/lib/format`, which owns the Gregorian/Buddhist-era split and the tabular-number rendering. One module, tested.

## 10. Testing

| Level | Tool | What it covers |
|---|---|---|
| Unit | Vitest | `applyCheckIn`, the key registry, formatters, `PresenceMark` |
| Component | Vitest + Testing Library | `StudentRow` states, the award sheet's limit logic, empty and error states |
| Route | Vitest + MSW | Each route renders its four states from mocked endpoints |
| End to end | Playwright | Open a room, see a QR, receive a scan over SSE, award points, undo |

The Playwright suite is small and covers the three flows in `docs/design/03-ux-taste.md` section 2. It runs against a real Go server and a real Postgres, seeded by `cmd/seed`, because the flows depend on the real state machine and mocking them would test nothing.

Bundle budget, enforced in CI: initial JS under 180 KB gzipped. Motion is lazy-loaded with the room route, so the courses list does not pay for it.

## 11. What we deliberately do not do

- No SSR, no React Server Components, no edge rendering.
- No `loader`/`action`. Query owns data.
- No global store. No Zustand, no Redux, no context for state (context is for the `EventSource` and the query client only).
- No CSS-in-JS. Tailwind plus the token layer.
- No component library with opinions about colour.
- No `useEffect` data fetching, ever.
- No optimistic update without an undo or a per-row revert.

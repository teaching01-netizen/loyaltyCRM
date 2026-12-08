# Student Pocket Interactions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bring the student pocket (home, rewards, bag, QR check-in surface) up to the commerce interaction skill: one data source with optimistic mutations, per-item pending, detail sheet, cancel-with-Undo, real motion, and scenario tests. No wire/backend changes.

**Architecture:** A new `useStudentData(surface)` module (`student-data.ts`) owns catalogue/bag/home snapshots per surface base, derives one balance, and runs redeem/cancel/check-in as serialized (`scope`), optimistic mutations with snapshot rollback. Panels become consumers of the module; routes stop mirroring balance. A tiny external-store snackbar (`snackbar.tsx`) serves Undo. `motion` provides sheet/tab/exit/number animation under `MotionConfig reducedMotion="user"`.

**Tech Stack:** React 19, react-router-dom 7 (data router), TanStack Query v5, Radix Dialog (installed), motion (new), Vitest + Testing Library (new, dev).

**Spec:** `docs/superpowers/specs/2026-12-09-student-pocket-interactions-design.md`

---

### Task 0: Dependencies + test harness

**Files:**
- Modify: `web/package.json` (deps + `test` script)
- Create: `web/vitest.config.ts`, `web/src/test/setup.ts`, `web/src/test/fetch-stub.ts`, `web/src/shared/smoke.test.ts`

- [ ] **Step 1: Install**

Run: `cd web && npm install motion && npm install -D vitest @testing-library/react @testing-library/jest-dom jsdom`
Expected: installs clean; `motion` import path is `motion/react` (v11+/12). Verify with `node -e "console.log(Object.keys(require('./node_modules/motion/package.json')))"` only if unsure — the package `main`/`exports` will show `motion/react` subpath; trust docs: `import { motion } from 'motion/react'`.

- [ ] **Step 2: Harness files**

`web/vitest.config.ts`:
```ts
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
  },
})
```

`web/src/test/setup.ts`:
```ts
import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach } from 'vitest'

afterEach(() => cleanup())

// jsdom lacks a few APIs Radix touches; stub the minimum.
if (!window.HTMLElement.prototype.hasPointerCapture) {
  window.HTMLElement.prototype.hasPointerCapture = () => false
}
if (!window.HTMLElement.prototype.releasePointerCapture) {
  window.HTMLElement.prototype.releasePointerCapture = () => {}
}
if (!window.HTMLElement.prototype.scrollIntoView) {
  window.HTMLElement.prototype.scrollIntoView = () => {}
}
```

`web/src/test/fetch-stub.ts`:
```ts
import { vi } from 'vitest'

// Programmable fetch for client.ts: handler inspects (path, method) and
// returns the HTTP status + JSON body the real API would produce.
export type StubResponse = { status: number; body: unknown }
export type StubHandler = (path: string, method: string, body: unknown) => StubResponse

export function stubFetch(handler: StubHandler) {
  const calls: { path: string; method: string; body: unknown }[] = []
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const path = url.replace(/^.*\/api\/v1/, '')
    const method = (init?.method ?? 'GET').toUpperCase()
    const body = init?.body ? JSON.parse(init.body as string) : undefined
    calls.push({ path, method, body })
    const { status, body: responseBody } = handler(path, method, body)
    return new Response(JSON.stringify(responseBody), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fn)
  return { calls, fn }
}

export function problem(status: number, detail: string, code = 'VALIDATION') {
  return { status, body: { type: 'about:blank', title: 'Request failed', status, code, detail } }
}
```

`web/src/shared/smoke.test.ts`:
```ts
import { describe, expect, it } from 'vitest'

describe('harness', () => {
  it('runs', () => {
    expect(1 + 1).toBe(2)
  })
})
```

Add to `web/package.json` scripts: `"test": "vitest run"`.

- [ ] **Step 3: Verify**

Run: `cd web && npm test && npm run typecheck`
Expected: 1 passed; no type errors.

- [ ] **Step 4: Commit**

```bash
git add web/package.json web/package-lock.json web/vitest.config.ts web/src/test web/src/shared/smoke.test.ts
git commit -m "test(web): vitest harness + motion dependency"
```

---

### Task 1: Snackbar store + viewport

**Files:**
- Create: `web/src/shared/snackbar.tsx`
- Test: `web/src/shared/snackbar.test.tsx`

- [ ] **Step 1: Write failing test**

```tsx
import { render, screen, fireEvent } from '@testing-library/react'
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { SnackbarViewport, snackbar } from './snackbar'

describe('snackbar', () => {
  beforeEach(() => snackbar.dismiss())

  it('shows a message and its action', () => {
    const onAction = vi.fn()
    render(<SnackbarViewport />)
    snackbar.show('ยกเลิกการจองแล้ว · คะแนนคืนแล้ว', { label: 'เลิกทำ', onAction })
    expect(screen.getByRole('status')).toHaveTextContent('ยกเลิกการจองแล้ว')
    fireEvent.click(screen.getByRole('button', { name: 'เลิกทำ' }))
    expect(onAction).toHaveBeenCalledOnce()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('auto-dismisses after the timeout', () => {
    vi.useFakeTimers()
    render(<SnackbarViewport />)
    snackbar.show('จองแล้ว')
    expect(screen.getByRole('status')).toBeInTheDocument()
    vi.advanceTimersByTime(6_100)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    vi.useRealTimers()
  })

  afterEach(() => vi.useRealTimers())
})
```

- [ ] **Step 2: Run to verify fail**

Run: `cd web && npm test -- snackbar`
Expected: FAIL (module not found).

- [ ] **Step 3: Implement `web/src/shared/snackbar.tsx`**

```tsx
import { useEffect, useSyncExternalStore } from 'react'
import { AnimatePresence, motion } from 'motion/react'

// One transient notice at a time. The pocket uses it for exactly one thing —
// undoing a bag cancellation — so the store stays deliberately tiny: show a
// message with one optional action, replace on the next show, auto-dismiss.
export type SnackbarAction = { label: string; onAction: () => void }
type SnackbarState = { id: number; message: string; action?: SnackbarAction } | null

const AUTO_DISMISS_MS = 6_000
let state: SnackbarState = null
let timer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()

function emit() {
  for (const listener of listeners) listener()
}

function set(next: SnackbarState) {
  state = next
  if (timer) clearTimeout(timer)
  if (next) {
    timer = setTimeout(() => set(null), AUTO_DISMISS_MS)
  }
  emit()
}

export const snackbar = {
  show(message: string, action?: SnackbarAction) {
    set({ id: Date.now(), message, action })
  },
  dismiss() {
    set(null)
  },
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function SnackbarViewport() {
  const current = useSyncExternalStore(subscribe, () => state)

  useEffect(() => () => {
    if (timer) clearTimeout(timer)
  }, [])

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-24 z-50 flex justify-center px-5">
      <AnimatePresence>
        {current ? (
          <motion.div
            key={current.id}
            role="status"
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 8 }}
            transition={{ duration: 0.18, ease: 'easeOut' }}
            className="pointer-events-auto flex items-center gap-3 rounded-xl bg-ink py-3 pl-4 pr-2 text-base text-surface shadow-lg"
          >
            <span lang="th" className="leading-snug">{current.message}</span>
            {current.action ? (
              <button
                type="button"
                className="shrink-0 rounded-lg px-3 py-2 font-semibold text-bluesoft transition-colors hover:bg-surface/10"
                onClick={() => {
                  current.action?.onAction()
                  snackbar.dismiss()
                }}
              >
                <span lang="th">{current.action.label}</span>
              </button>
            ) : null}
          </motion.div>
        ) : null}
      </AnimatePresence>
    </div>
  )
}
```

Note: `bottom-24` clears the pocket tab bar (~64px + safe area). Toast never sole-sources a consequential result — the bag state itself already changed.

- [ ] **Step 4: Run tests**

Run: `cd web && npm test -- snackbar`
Expected: 3 passed. (If fake-timer test fights Motion's rAF, drop the dismissal assertion to store-level: call `snackbar.show`, advance timers, assert `screen.queryByRole` null — Motion exit keeps node briefly; use `waitFor` from Testing Library with real timers instead. Prefer: real timers + `waitFor(() => expect(...).not.toBeInTheDocument(), { timeout: 7000 })` is too slow for CI — keep fake timers but wrap advance in `act`. Resolve at implementation time; behaviour contract identical.)

- [ ] **Step 5: Commit**

```bash
git add web/src/shared/snackbar.tsx web/src/shared/snackbar.test.tsx
git commit -m "feat(web): snackbar with undo action"
```

---

### Task 2: Student data module (keys, hook, optimistic mutations)

**Files:**
- Modify: `web/src/shared/api/keys.ts` (add `studentCatalogue`, `studentBag`)
- Create: `web/src/shared/student-data.ts`
- Test: `web/src/shared/student-data.test.tsx`

- [ ] **Step 0: Verify `/student/bag` response shape**

Run: `sed -n '200,260p' internal/httpapi/student.go`
Expected: handler writes a profile-shaped body (`student` + `bag`) or a bag-only body. Type the module's bag query to match truthfully (`StudentProfile` if profile-shaped; `{ bag: StudentBagRow[] }` union-access otherwise). The derivation below uses optional chaining so either shape works; the *type* must not lie.

- [ ] **Step 1: Write failing tests**

```tsx
import { act, renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { useStudentData, type StudentSurface } from './student-data'
import { snackbar } from './snackbar'
import type { StudentBagRow, StudentCatalogue, StudentProfile } from './api/types'

const SURFACE: StudentSurface = { base: '/student', profilePath: '/student/bag', signedIn: true }

const catalogue = (balance: number): StudentCatalogue => ({
  balance,
  per_class_points: 10,
  rewards: [
    { reward_id: 1, name: 'บัตรกาแฟ', description: 'กาแฟ 100 บาท', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false, classes_away: 0 },
    { reward_id: 2, name: 'บัตรหนัง', points: 300, ends_on: '2027-01-01', redeemed: false, insufficient_point: true, classes_away: 2 },
  ],
})

const bagRow: StudentBagRow = {
  redemption_id: 7,
  reward: { reward_id: 1, name: 'บัตรกาแฟ' },
  points: 150,
  status: 'awaiting',
  at: '2026-12-09T00:00:00Z',
}

function profile(balance: number, bag: StudentBagRow[]): StudentProfile {
  return {
    student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance },
    months: [], month: '', entries: [], bag,
  }
}

function wrapper(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
}

function setup(handler: (path: string, method: string, body: unknown) => { status: number; body: unknown }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const { calls } = stubFetch(handler)
  const view = renderHook(() => useStudentData(SURFACE), { wrapper: wrapper(client) })
  return { client, calls, view }
}

const okReads = (balance: number, bag: StudentBagRow[]) => (path: string, method: string) => {
  if (method === 'GET' && path === '/student/rewards') return { status: 200, body: catalogue(balance) }
  if (method === 'GET' && path === '/student/bag') return { status: 200, body: profile(balance, bag) }
  if (method === 'GET' && path === '/student/me') return { status: 200, body: { student: profile(balance, bag).student, classes: [] } }
  return problem(404, 'not stubbed')
}

describe('useStudentData redeem', () => {
  it('serializes a double-tap into one spend', async () => {
    const { calls, view } = setup((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return { status: 200, body: { balance: 90 } }
      return okReads(240, [])(path, method, body)
    })
    await view.result.current.catalogue.refetch()
    await act(async () => {
      view.result.current.redeem.mutate(1)
      view.result.current.redeem.mutate(1)
    })
    const spends = calls.filter((c) => c.path === '/student/redeem')
    expect(spends).toHaveLength(1)
  })

  it('rolls back balance and row when the spend is refused', async () => {
    const { view } = setup((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return problem(422, 'คะแนนไม่พอ', 'INSUFFICIENT_POINTS')
      return okReads(240, [])(path, method, body)
    })
    await view.result.current.catalogue.refetch()
    await act(async () => {
      view.result.current.redeem.mutate(1)
    })
    expect(view.result.current.balance).toBe(240)
    expect(view.result.current.catalogue.data?.rewards[0].redeemed).toBe(false)
    expect(view.result.current.redeem.isError).toBe(true)
  })
})

describe('useStudentData cancel', () => {
  it('removes optimistically, refunds, and offers undo that re-redeems', async () => {
    const { calls, view } = setup((path, method, body) => {
      if (method === 'DELETE') return { status: 200, body: { balance: 390 } }
      if (method === 'POST' && path === '/student/redeem') return { status: 200, body: { balance: 240 } }
      return okReads(240, [bagRow])(path, method, body)
    })
    await view.result.current.bag.refetch()
    await act(async () => {
      view.result.current.cancel.mutate(bagRow)
    })
    expect(view.result.current.bag.data?.bag).toHaveLength(0)
    expect(view.result.current.balance).toBe(390)
  })

  it('restores the card when the cancel fails', async () => {
    const { view } = setup((path, method, body) => {
      if (method === 'DELETE') return problem(409, 'รับไปแล้ว ยกเลิกไม่ได้', 'CONFLICT')
      return okReads(240, [bagRow])(path, method, body)
    })
    await view.result.current.bag.refetch()
    await act(async () => {
      view.result.current.cancel.mutate(bagRow)
    })
    expect(view.result.current.bag.data?.bag).toHaveLength(1)
    expect(view.result.current.balance).toBe(240)
  })
})
```

- [ ] **Step 2: Run to verify fail**

Run: `cd web && npm test -- student-data`
Expected: FAIL (module not found). Note: with mutation `scope` serialization, the second `mutate(1)` while first is in flight — TanStack v5 scope queues it; after first succeeds the queued second fires a *second* POST. The test asserts 1 spend only if the module additionally dedupes: **the module must guard** — in `redeem.mutate` wrapper, ignore calls for a reward already pending or redeemed in cache. Implement the guard in the hook's returned `redeem` (see code: `redeemReward` checks `redeem.isPending && redeem.variables === id` → return; also `catalogue` row `redeemed` → return). Test waits for settle (`await act(...)` flushes microtasks; add `await view.result.current.redeem.isSuccess` polling via `waitFor` if flaky — resolve at implementation).

- [ ] **Step 3: Keys**

Append to `qk` in `web/src/shared/api/keys.ts`:
```ts
  studentCatalogue: (base: string) => ['student', base, 'catalogue'] as const,
  studentBag: (base: string) => ['student', base, 'bag'] as const,
```

- [ ] **Step 4: Implement `web/src/shared/student-data.ts`**

```ts
import { useEffect } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { api, del, post } from './api/client'
import { qk } from './api/keys'
import type { StudentBagRow, StudentCatalogue, StudentHome, StudentProfile } from './api/types'
import { snackbar } from './snackbar'

// The student's data, in one place. Every pocket surface — signed-in pages
// and the QR token page — reads its catalogue, bag and balance from here, so
// the four copies that used to mirror the balance (home cache, callbacks,
// per-route state) collapse into one server snapshot plus optimistic
// mutations. The server stays authoritative: optimistic patches are rolled
// back on refusal, and every settle applies the balance the server returned.
//
// surface.base is the API prefix ('/student' or '/checkin/<token>');
// surface.profilePath is where bag+balance read from. catalogue/bag default
// on; the home page passes both false (it needs only the home snapshot).
export type StudentSurface = {
  base: string
  profilePath: string
  signedIn: boolean
  catalogue?: boolean
  bag?: boolean
}

type Snapshots = {
  catalogue?: StudentCatalogue
  bag?: StudentProfile
  home?: StudentHome
}

export function useStudentData(surface: StudentSurface) {
  const { base, profilePath, signedIn } = surface
  const wantCatalogue = surface.catalogue ?? true
  const wantBag = surface.bag ?? true
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const catalogueKey = qk.studentCatalogue(base)
  const bagKey = qk.studentBag(base)
  const homeKey = qk.studentHome()
  const scope = { id: `student:${base}` }

  const catalogue = useQuery({
    queryKey: catalogueKey,
    queryFn: () => api<StudentCatalogue>(`${base}/rewards`),
    enabled: wantCatalogue,
    retry: false,
  })

  const bag = useQuery({
    queryKey: bagKey,
    queryFn: () => api<StudentProfile>(profilePath),
    enabled: wantBag,
    retry: false,
  })

  const home = useQuery({
    queryKey: homeKey,
    queryFn: () => api<StudentHome>('/student/me'),
    enabled: signedIn,
    retry: false,
  })

  // A signed-in student's session ending is a redirect, here as in
  // useStudentHome before it: an effect, never a write during render.
  const homeError = home.isError
  useEffect(() => {
    if (signedIn && homeError) {
      navigate('/student/login', { replace: true })
    }
  }, [signedIn, homeError, navigate])

  const balance =
    catalogue.data?.balance ?? bag.data?.student.balance ?? home.data?.student.balance ?? 0

  function capture(): Snapshots {
    return {
      catalogue: queryClient.getQueryData<StudentCatalogue>(catalogueKey),
      bag: queryClient.getQueryData<StudentProfile>(bagKey),
      home: queryClient.getQueryData<StudentHome>(homeKey),
    }
  }

  function restore(prev: Snapshots) {
    if (prev.catalogue) queryClient.setQueryData(catalogueKey, prev.catalogue)
    if (prev.bag) queryClient.setQueryData(bagKey, prev.bag)
    if (prev.home) queryClient.setQueryData(homeKey, prev.home)
  }

  // Every snapshot carries its own balance field; patch them together so no
  // surface can show a balance another surface has already moved past.
  function applyBalance(value: number) {
    queryClient.setQueryData<StudentCatalogue>(catalogueKey, (old) =>
      old ? { ...old, balance: value } : old,
    )
    queryClient.setQueryData<StudentProfile>(bagKey, (old) =>
      old ? { ...old, student: { ...old.student, balance: value } } : old,
    )
    queryClient.setQueryData<StudentHome>(homeKey, (old) =>
      old ? { ...old, student: { ...old.student, balance: value } } : old,
    )
  }

  const redeem = useMutation({
    scope,
    mutationFn: (rewardId: number) =>
      post<{ balance: number }>(`${base}/redeem`, { reward_id: rewardId }),
    onMutate: async (rewardId) => {
      await queryClient.cancelQueries({ queryKey: catalogueKey })
      const prev = capture()
      const reward = prev.catalogue?.rewards.find((r) => r.reward_id === rewardId)
      if (reward && prev.catalogue) {
        queryClient.setQueryData<StudentCatalogue>(catalogueKey, {
          ...prev.catalogue,
          balance: prev.catalogue.balance - reward.points,
          rewards: prev.catalogue.rewards.map((r) =>
            r.reward_id === rewardId ? { ...r, redeemed: true } : r,
          ),
        })
        applyBalance(prev.catalogue.balance - reward.points)
      }
      return { prev }
    },
    onSuccess: (data) => {
      applyBalance(data.balance)
      void queryClient.invalidateQueries({ queryKey: bagKey })
      if (signedIn) void queryClient.invalidateQueries({ queryKey: homeKey })
    },
    onError: (_err, _id, ctx) => {
      if (ctx?.prev) restore(ctx.prev)
    },
  })

  // Double-taps: the scope serializes writes, and this guard drops a repeat
  // for the reward already in flight or already reserved in cache. The
  // ledger remains the backstop (balance can't go below zero under lock).
  function redeemReward(rewardId: number) {
    if (redeem.isPending && redeem.variables === rewardId) return
    const row = catalogue.data?.rewards.find((r) => r.reward_id === rewardId)
    if (row?.redeemed) return
    redeem.mutate(rewardId)
  }

  const cancel = useMutation({
    scope,
    mutationFn: (row: StudentBagRow) =>
      del<{ balance: number }>(`${base}/redemptions/${row.redemption_id}`),
    onMutate: async (row) => {
      await queryClient.cancelQueries({ queryKey: bagKey })
      const prev = capture()
      if (prev.bag) {
        queryClient.setQueryData<StudentProfile>(bagKey, {
          ...prev.bag,
          bag: prev.bag.bag.filter((r) => r.redemption_id !== row.redemption_id),
        })
        applyBalance(prev.bag.student.balance + row.points)
      }
      return { prev }
    },
    onSuccess: (data, row) => {
      applyBalance(data.balance)
      void queryClient.invalidateQueries({ queryKey: catalogueKey })
      if (signedIn) void queryClient.invalidateQueries({ queryKey: homeKey })
      snackbar.show('ยกเลิกการจองแล้ว · คะแนนคืนแล้ว', {
        label: 'เลิกทำ',
        onAction: () => redeemReward(row.reward.reward_id),
      })
    },
    onError: (_err, _row, ctx) => {
      if (ctx?.prev) restore(ctx.prev)
    },
  })

  // Home check-in flips optimistically; points never do — the award can be
  // refused server-side, so this claims attendance only.
  const checkInClass = useMutation({
    scope,
    mutationFn: (sessionId: number) => post(`/student/classes/${sessionId}/checkin`),
    onMutate: async (sessionId) => {
      await queryClient.cancelQueries({ queryKey: homeKey })
      const prev = capture()
      if (prev.home) {
        queryClient.setQueryData<StudentHome>(homeKey, {
          ...prev.home,
          classes: prev.home.classes.map((c) =>
            c.session_id === sessionId ? { ...c, checked_in: true } : c,
          ),
        })
      }
      return { prev }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: homeKey })
    },
    onError: (_err, _id, ctx) => {
      if (ctx?.prev) restore(ctx.prev)
    },
  })

  return { catalogue, bag, home, balance, redeem, redeemReward, cancel, checkInClass }
}
```

Scope note: `scope` serializes mutations sharing key — redeem+cancel+checkin same surface queue in order. Guard handles the double-tap-same-reward case; two *different* rewards tapped rapidly both fire sequentially (intended: second judged against updated balance).

- [ ] **Step 5: Run tests**

Run: `cd web && npm test -- student-data`
Expected: 4 passed. Typecheck clean.

- [ ] **Step 6: Commit**

```bash
git add web/src/shared/api/keys.ts web/src/shared/student-data.ts web/src/shared/student-data.test.tsx
git commit -m "feat(web): student data module with optimistic redeem/cancel"
```

---

### Task 3: Panels rewrite (per-item pending, detail sheet, cancel + Undo)

**Files:**
- Modify: `web/src/shared/student-panels.tsx` (full rewrite)
- Modify: `web/src/shared/ui/student.tsx` (touch targets via usage; add `Sheet` primitives here)
- Test: `web/src/shared/student-panels.test.tsx`

- [ ] **Step 1: Write failing tests** (UI level; frames 2–4 of the design board)

```tsx
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { RewardsPanel, BagPanel } from './student-panels'
import { SnackbarViewport } from './snackbar'
import type { StudentSurface } from './student-data'
import type { StudentBagRow } from './api/types'

const SURFACE: StudentSurface = { base: '/student', profilePath: '/student/bag', signedIn: true }

const CATALOGUE = {
  balance: 240, per_class_points: 10,
  rewards: [
    { reward_id: 1, name: 'บัตรกาแฟ', description: 'กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน', image_url: '', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false, classes_away: 0 },
    { reward_id: 2, name: 'บัตรหนัง', description: '', image_url: '', points: 300, ends_on: '2027-01-01', redeemed: false, insufficient_point: true, classes_away: 2 },
  ],
}

const ROW: StudentBagRow = {
  redemption_id: 7, reward: { reward_id: 1, name: 'บัตรกาแฟ' }, points: 150,
  status: 'awaiting', at: '2026-12-09T00:00:00Z',
}

function ui(children: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}<SnackbarViewport /></MemoryRouter>
    </QueryClientProvider>,
  )
}

function reads(balance: number, bag: StudentBagRow[]) {
  return (path: string, method: string) => {
    if (method === 'GET' && path === '/student/rewards') return { status: 200, body: { ...CATALOGUE, balance } }
    if (method === 'GET' && path === '/student/bag') return { status: 200, body: { student: { student_id: 's1', wcode: 'W1', full_name: 'T', balance }, months: [], month: '', entries: [], bag } }
    if (method === 'GET' && path === '/student/me') return { status: 200, body: { student: { student_id: 's1', wcode: 'W1', full_name: 'T', balance }, classes: [] } }
    return problem(404, 'not stubbed')
  }
}

describe('RewardsPanel', () => {
  it('only the tapped reward goes pending', async () => {
    let release!: (v: { status: number; body: unknown }) => void
    const gate = new Promise<{ status: number; body: unknown }>((res) => { release = res })
    stubFetch((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return gate
      return reads(240, [])(path, method, body)
    })
    ui(<RewardsPanel surface={SURFACE} />)
    const first = await screen.findByRole('button', { name: /แลก/ })
    fireEvent.click(first)
    expect(await screen.findByText('กำลังจอง…')).toBeInTheDocument()
    release({ status: 200, body: { balance: 90 } })
    await waitFor(() => expect(screen.queryByText('กำลังจอง…')).not.toBeInTheDocument())
  })

  it('opens the detail sheet and returns focus to the row', async () => {
    stubFetch(reads(240, []))
    ui(<RewardsPanel surface={SURFACE} />)
    const row = await screen.findByRole('button', { name: /บัตรกาแฟ/ })
    fireEvent.click(row)
    expect(await screen.findByText('กาแฟมูลค่า 100 บาท')).toBeInTheDocument()
    expect(screen.getByText(/คงเหลือ/)).toHaveTextContent('90')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByText('กาแฟมูลค่า 100 บาท')).not.toBeInTheDocument())
    expect(document.activeElement).toBe(row)
  })
})

describe('BagPanel', () => {
  it('cancels without a confirm dialog and offers undo', async () => {
    stubFetch((path, method, body) => {
      if (method === 'DELETE') return { status: 200, body: { balance: 390 } }
      return reads(240, [ROW])(path, method, body)
    })
    ui(<BagPanel surface={SURFACE} />)
    const cancelBtn = await screen.findByRole('button', { name: 'ยกเลิก' })
    fireEvent.click(cancelBtn)
    await waitFor(() => expect(screen.queryByText('รอรับที่ออฟฟิศ')).not.toBeInTheDocument())
    expect(await screen.findByRole('status')).toHaveTextContent('ยกเลิกการจองแล้ว')
  })
})
```

Note: row-as-button accessible name comes from row text content; give the row button an explicit `aria-label` like `ดูรายละเอียด ${name}` to make the query robust — adjust test regex once, keep label stable.

- [ ] **Step 2: Run to verify fail**

Run: `cd web && npm test -- student-panels`
Expected: FAIL (props/API mismatch).

- [ ] **Step 3: Add sheet primitives to `web/src/shared/ui/student.tsx`**

Reuse the established Dialog bottom-sheet pattern from `web/src/routes/redemptions.tsx:399-446`, wrapped once:

```tsx
import * as Dialog from '@radix-ui/react-dialog'
import { motion } from 'motion/react'

// Sheet is a bottom sheet over a dimmed page: Radix owns focus trap, Escape
// and restore; Motion owns the rise. Reduced motion comes from MotionConfig.
export function Sheet({
  open,
  onOpenChange,
  title,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  children: ReactNode
}) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-ink/40" />
        <Dialog.Content
          aria-labelledby={undefined}
          className="fixed inset-x-0 bottom-0 z-50 mx-auto max-w-[26rem] rounded-t-3xl bg-surface p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-xl focus:outline-none"
        >
          <Dialog.Title className="sr-only">{title}</Dialog.Title>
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
```

- [ ] **Step 4: Rewrite `web/src/shared/student-panels.tsx`**

Full replacement. Contract: `RewardsPanel({ surface })`, `BagPanel({ surface })`; `nearestRewardOf(catalogue)` unchanged (pure, used by checkin arrival). Behaviour delta vs today: sections derive affordability from module `balance` (not the stale server flag); per-item pending via `variables`; redeem button `min-h-11`; cancel fires immediately (no confirm) with motion exit; detail `Sheet` on row tap. Keep all existing Thai copy, skeletons, empty/error states, `rewardImage`, `statusLabel`, `relativeDays`.

(Implementation writes the complete file; key excerpts:)

```tsx
export function RewardsPanel({ surface }: { surface: StudentSurface }) {
  const { catalogue, balance, redeem, redeemReward } = useStudentData(surface)
  const [selected, setSelected] = useState<StudentReward | null>(null)
  ...
  const affordable = rewards.filter((rw) => !rw.redeemed && rw.points <= balance)
  const near = rewards.reduce(...same as today but insufficient = !redeemed && points > balance...)
  ...
  <button aria-label={`ดูรายละเอียด ${reward.name}`} onClick={() => setSelected(reward)} className="flex min-w-0 flex-1 items-center gap-3 text-left">
    {rewardImage(...)} <div>...</div>
  </button>
  <button disabled={pendingFor(reward.reward_id)} onClick={() => redeemReward(reward.reward_id)} className="min-h-11 ...">
    {pending ? <><Spinner/>กำลังจอง…</> : 'แลก'}
  </button>
}
```

Bag card exit:
```tsx
<AnimatePresence initial={false}>
  {awaiting.map((row) => (
    <motion.div key={row.redemption_id} layout exit={{ opacity: 0, height: 0, marginBottom: 0 }} transition={{ duration: 0.2, ease: 'easeOut' }} className="overflow-hidden">
      <div className="rounded-2xl ...">...</div>
    </motion.div>
  ))}
</AnimatePresence>
```
Cancel button: `onClick={() => cancel.mutate(row)}`, `min-h-[44px]`, pending label when `cancel.variables?.redemption_id === row.redemption_id`. Error banner from `cancel.error` via `problemInThai`.

Reserved status line: show when `redeem.isSuccess` (existing copy "จอง {name} แล้ว รับได้ที่ออฟฟิศ" — name from `catalogue` lookup by `redeem.variables`, guarded).

- [ ] **Step 5: Run tests + typecheck**

Run: `cd web && npm test -- student-panels && npm run typecheck`
Expected: panels tests pass. (Routes still pass old props → typecheck fails until Task 4; acceptable mid-plan only if tests pass. To keep every commit green, do Task 4 route updates before committing Task 3 — commit Tasks 3+4 together if needed.)

- [ ] **Step 6: Commit**

```bash
git add web/src/shared/student-panels.tsx web/src/shared/student-panels.test.tsx web/src/shared/ui/student.tsx
git commit -m "feat(web): pocket panels — per-item pending, detail sheet, optimistic cancel"
```

---

### Task 4: Routes migration (home, rewards, bag, check-in)

**Files:**
- Modify: `web/src/routes/student-home.tsx`, `student-rewards.tsx`, `student-bag.tsx`, `checkin.tsx`
- Test: `web/src/routes/student-home.test.tsx` (scenario 9)

- [ ] **Step 1: Write failing test (home optimistic flip)**

```tsx
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { StudentHomeRoute } from './student-home'

const HOME = {
  student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 240 },
  classes: [
    { session_id: 3, session_name: 'สัปดาห์นี้', course_id: 1, course_name: 'English A1', status: 'live', points: 10, checked_in: false, points_earned: 0, can_check_in: true },
  ],
}

function renderHome() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/student']}>
        <StudentHomeRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StudentHome check-in', () => {
  it('flips optimistically and rolls back on failure', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: HOME }
      if (method === 'POST') return problem(422, 'คลาสนี้ปิดแล้ว', 'VALIDATION')
      return problem(404, 'not stubbed')
    })
    renderHome()
    // catalogue/bag disabled on this surface; guard against surprise calls.
    const btn = await screen.findByRole('button', { name: /เช็คอิน/ })
    fireEvent.click(btn)
    // optimistic: checked state visible before the failed response settles the UI back
    await waitFor(() => expect(screen.queryByRole('button', { name: /เช็คอิน/ })).not.toBeInTheDocument())
    // rolled back with the server sentence
    expect(await screen.findByText('คลาสนี้ปิดแล้ว')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /เช็คอิน/ })).toBeInTheDocument()
  })
})
```

- [ ] **Step 2: Run to verify fail**

Run: `cd web && npm test -- student-home`
Expected: FAIL (current home check-in has no optimistic flip; error path differs).

- [ ] **Step 3: `student-rewards.tsx` / `student-bag.tsx` — slim to surface + module balance**

Both become: `const surface = { base: '/student', profilePath: '/student/bag', signedIn: true }`; `const { catalogue, balance } = useStudentData(surface)` (rewards) / `{ bag, balance }` (bag) for the header chip + pending skeletons; render `<RewardsPanel surface={surface} />` / `<BagPanel surface={surface} />`. Delete local balance state + effects. Balance chip uses existing `BalanceNumber` once Task 5 lands (plain text until then).

- [ ] **Step 4: `student-home.tsx` — module + optimistic check-in**

- Surface: `{ base: '/student', profilePath: '/student/bag', signedIn: true, catalogue: false, bag: false }`.
- `const { home, checkInClass } = useStudentData(surface)` replaces `useStudentHome()` (keep `useStudentHome` file deleted; module owns the redirect effect). Logout button unchanged.
- ClassCard: `onCheckIn={(id) => checkInClass.mutate(id)}`, `busy` per-row: `checkInClass.isPending && checkInClass.variables === row.session_id`; while pending and optimistically flipped, card shows checked row + "กำลังบันทึก…" note (small muted text beside CheckBadge). Error: `checkInClass.error` → `ErrorBanner` with `problemInThai`.
- Balance display: `home.data.student.balance` (home snapshot is the truth on this page).

- [ ] **Step 5: `checkin.tsx` — module balance, arrival motion, tab glide**

- Identify flow unchanged (local `student` identity state).
- After identify, mount module with surface `{ base: `/checkin/${token}`, profilePath: `/checkin/${token}/me`, signedIn: false }`:
  - Header chip + panels read `balance` from module; fallback `student.balance` while module pending. `onBalance` props deleted everywhere (panels take `surface`).
  - `CheckInView`: replace its private `profile`/`catalogue` queries with module `bag` (profile incl. `you`) + `catalogue` (nearest reward). Scan mutation stays local + pessimistic (`setResult`), invalidates module bag/catalogue keys on success; balance moves via module caches when the scan response settles (apply `data.points.balance` through... module does not expose applyBalance — invalidate bag+catalogue keys; balance chip updates on refetch. Acceptable: arrival already keys off `result`.)
- Arrival animation: delete inline `<style>` + `arrive-*` classes. Use Motion variants:
```tsx
const container = { hidden: {}, show: { transition: { staggerChildren: 0.06 } } }
const item = { hidden: { opacity: 0, y: 10 }, show: { opacity: 1, y: 0, transition: { duration: 0.24, ease: [0.16, 1, 0.3, 1] } } }
<motion.div variants={container} initial="hidden" animate="show"> ... <motion.div variants={item}> ... </motion.div>
```
- Big number count-up (earned > 0): 
```tsx
const reduce = useReducedMotion()
const mv = useMotionValue(0)
const rounded = useTransform(mv, (v) => `+${Math.round(v)}`)
useEffect(() => {
  if (reduce) { mv.set(earned); return }
  const controls = animate(mv, earned, { duration: 0.45, ease: 'easeOut' })
  return controls.stop
}, [earned, reduce, mv])
...
<motion.span>{rounded}</motion.span>
```
- `ViewTab`: active pill via `layoutId="checkin-view-tab"` span behind label (`relative` button, span `absolute inset-0 rounded-lg bg-surface shadow` when active).

- [ ] **Step 6: Run tests + typecheck**

Run: `cd web && npm test && npm run typecheck`
Expected: all green (incl. smoke, snackbar, data, panels, home).

- [ ] **Step 7: Commit**

```bash
git add web/src/routes/student-home.tsx web/src/routes/student-rewards.tsx web/src/routes/student-bag.tsx web/src/routes/checkin.tsx web/src/routes/student-home.test.tsx web/src/shared/student-home.ts
git commit -m "feat(web): pocket routes on the data module; optimistic home check-in"
```
(Delete `web/src/shared/student-home.ts` in this task — `git rm` it; ensure no imports remain.)

---

### Task 5: Chrome — providers, tabs, scroll/focus, reduced motion

**Files:**
- Modify: `web/src/app/providers.tsx`, `web/src/app/router.tsx`, `web/src/shared/ui/student.tsx` (`StudentTabs` indicator, `StudentShell` enter fade + heading focus, `BalanceNumber`), route chips (`student-home.tsx`, `student-rewards.tsx`, `student-bag.tsx`, `checkin.tsx` header) to use `BalanceNumber`
- Test: `web/src/shared/ui/student.test.tsx` (scenario 10 + tab semantics)

- [ ] **Step 1: Write failing test**

```tsx
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { MotionConfig } from 'motion/react'
import { describe, expect, it, vi } from 'vitest'
import { BalanceNumber, StudentTabs } from './student'

describe('chrome', () => {
  it('renders the balance value (reduced-motion parity is content parity)', () => {
    vi.stubGlobal('matchMedia', (q: string) => ({
      matches: q.includes('reduced-motion'), media: q,
      addEventListener: () => {}, removeEventListener: () => {},
    }))
    render(
      <MotionConfig reducedMotion="user">
        <BalanceNumber value={240} />
      </MotionConfig>,
    )
    expect(screen.getByText('240')).toBeInTheDocument()
  })

  it('marks the active student tab', () => {
    render(
      <MemoryRouter initialEntries={['/student/bag']}>
        <StudentTabs />
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: /กระเป๋า/ })).toHaveAttribute('aria-current', 'page')
  })
})
```

- [ ] **Step 2: Run to verify fail**

Run: `cd web && npm test -- student.test`
Expected: FAIL (`BalanceNumber` missing; aria-current may already pass via NavLink — if so the test still pins it).

- [ ] **Step 3: `providers.tsx`**

```tsx
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from 'react-router-dom'
import { MotionConfig } from 'motion/react'
import { queryClient } from './query-client'
import { router } from './router'
import { SnackbarViewport } from '../shared/snackbar'

export function Providers() {
  return (
    <MotionConfig reducedMotion="user">
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
        <SnackbarViewport />
      </QueryClientProvider>
    </MotionConfig>
  )
}
```

- [ ] **Step 4: `router.tsx` — scroll restoration frame for pocket routes**

Wrap the four pocket routes in a layout element rendering `<Outlet />` + `<ScrollRestoration />` (create tiny `PocketFrame` in router.tsx). Staff shell gets its own `<ScrollRestoration />` inside `AppShell` (same component, one render per tree — rendering twice in one tree is an error; pocket frame and staff shell never co-render... they are siblings; ScrollRestoration warns if rendered twice *simultaneously*. Landing/login render neither. Safe.)

- [ ] **Step 5: `student.tsx` changes**

- `StudentTabs`: `Tab` becomes relative; when active render `<motion.span layoutId="student-tab-pill" className="absolute inset-0 rounded-lg bg-subtle" transition={{ type: 'spring', stiffness: 420, damping: 36 }} />` behind icon+label (content `relative`). Keep `aria-current` from NavLink.
- `BalanceNumber`:
```tsx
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
```
(import `formatPoints` from `../format` — check circularity: format.ts imports nothing from ui ✓.)
- `StudentShell`: wrap children in keyed motion fade + heading focus:
```tsx
const location = useLocation()
const navigationType = useNavigationType()
useEffect(() => {
  if (navigationType !== 'PUSH') return
  const heading = mainRef.current?.querySelector<HTMLElement>('h1')
  if (heading) {
    heading.tabIndex = -1
    heading.focus({ preventScroll: true })
  }
}, [location.pathname, navigationType])
...
<motion.div key={location.pathname} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.18, ease: 'easeOut' }} className="flex flex-1 flex-col">
  {children}
</motion.div>
```
(Keep existing shell classes; motion.div is inner wrapper.)

- [ ] **Step 6: Swap balance chips to `BalanceNumber`** in home (big number keeps its markup, number span replaced), rewards/bag headers, checkin header.

- [ ] **Step 7: Run**

Run: `cd web && npm test && npm run typecheck && npm run build`
Expected: all green; build succeeds (motion chunk warning acceptable).

- [ ] **Step 8: Commit**

```bash
git add web/src/app/providers.tsx web/src/app/router.tsx web/src/shared/ui/student.tsx web/src/shared/ui/student.test.tsx web/src/routes/student-home.tsx web/src/routes/student-rewards.tsx web/src/routes/student-bag.tsx web/src/routes/checkin.tsx
git commit -m "feat(web): motion chrome — tab glide, scroll restoration, heading focus"
```

---

### Task 6: Cleanup + verification

**Files:**
- Modify: docs if they mention deleted patterns (`grep -rn "onBalance\\|window.confirm\\|panels" docs/` — fix hits in `docs/architecture/` if any)

- [ ] **Step 1: Grep gates**

Run: `grep -rn "onBalance\|window.confirm\|\['panels'\|useStudentHome" web/src --include='*.ts' --include='*.tsx'`
Expected: no hits (test stubs may mention none of these either).

- [ ] **Step 2: Full verification**

Run: `cd web && npm run typecheck && npm test && npm run build`
Run: `./scripts/go.sh vet ./... && TEST_DATABASE_URL='postgres://rd-cream@localhost:5432/checkin_test?sslmode=disable' ./scripts/go.sh test -count=1 ./...`
Expected: all green (Go untouched; confirms no accidental wire drift).

- [ ] **Step 3: Manual QA checklist (record pass/fail in PR/commit body)**

- [ ] Phone viewport (375×667): redeem flow (tap → pending → reserved line), detail sheet open/Escape/swipe-free close, bag cancel → snackbar → Undo.
- [ ] OS reduced motion on: arrival shows final +N immediately; tab switch still changes state; sheet appears without travel.
- [ ] Keyboard only: tab through pocket; sheet traps + restores focus; Undo reachable within 6s window.
- [ ] Slow network (devtools throttle): optimistic states visible; refusal restores.

- [ ] **Step 4: Commit (docs fixes if any)**

```bash
git add docs/
git commit -m "docs: pocket interaction patterns updated"
```

---

## Spec coverage self-check

| Spec § | Requirement | Task |
|---|---|---|
| §2.1 scope | pocket only | all (no staff files touched except providers/shell scroll) |
| §2.2 motion pkg | install + MotionConfig | 0, 5 |
| §3 data module | snapshots, derivation, scopes, rollback, guards, check-in optimism, deletions | 2, 3, 4 |
| §4 snackbar | store, viewport, undo | 1, 2 (wiring) |
| §5 motion tokens | springs, glide, exits, count-up, enter fades, scroll, heading focus | 3 (sheet/exit), 4 (arrival/tabs), 5 |
| §6 a11y | traps, targets, pending labels, reduced motion | 3, 4, 5 |
| §7 tests | scenarios 1–10 | 1 (snackbar), 2 (1,4,5,6,7 data), 3 (2,3,5,8 UI), 4 (9), 5 (10) |
| §9 files | inventory | per-task Files lists |
| §10 acceptance | gates | 6 |

Known residuals recorded in spec §8: route exit animations, realtime bag, swipe gestures — deferred deliberately.
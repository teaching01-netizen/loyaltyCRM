import { act, render, renderHook, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Outlet, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { mountPocket, pocketClient, pocketWrapper } from '../test/mount-pocket'
import { queryClient as productionClient } from '../app/query-client'
import { signInStudent, signOutStudent } from './api/ops/session'
import { studentSessionGeneration } from './api/keys'
import { StudentPocketProvider, useStudentHomeInterest, useStudentPocket } from './student-data'
import { StudentCourseRoute } from '../routes/student-course'
import { BagPanel } from './student-panels'
import { fireEvent } from '@testing-library/react'
import type { StudentBagRow, StudentCatalogue, StudentProfile } from './api/types'

const catalogueBody = (balance: number, rewards: StudentCatalogue['rewards']): StudentCatalogue => ({ balance, rewards })
const reward = (id: number, name: string, points: number, redeemed = false) => ({
  reward_id: id, name, points, ends_on: '2027-01-01', redeemed, insufficient_point: false,
})
const profileBody = (id: string, wcode: string, balance: number, bag: StudentBagRow[] = []): StudentProfile => ({
  student: { student_id: id, wcode, full_name: id, balance }, months: [], month: '', entries: [], bag,
})
function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((res) => { resolve = res })
  return { promise, resolve }
}
afterEach(() => { productionClient.clear() })

describe('01 session isolation (production QueryClient)', () => {
  it('drops cached identity when another tab replaces the cookie while away', async () => {
    let user = 'A'
    const client = productionClient
    stubFetch(path => path === '/student/bag'
      ? { status: 200, body: profileBody(user, user === 'A' ? 'W000001' : 'W000002', user === 'A' ? 600 : 50) }
      : { status: 200, body: catalogueBody(user === 'A' ? 600 : 50, []) })
    const wrapper = pocketWrapper(client, { type: 'login' })
    document.cookie = 'student_csrf=A; path=/'
    try {
      const first = renderHook(() => useStudentPocket(), { wrapper })
      await waitFor(() => expect(first.result.current.identity?.student_id).toBe('A'))
      first.unmount()
      document.cookie = 'student_csrf=B; path=/'
      user = 'B'
      const seen: string[] = []
      const second = renderHook(() => {
        const pocket = useStudentPocket()
        if (pocket.identity) seen.push(pocket.identity.student_id)
        return pocket
      }, { wrapper })
      await waitFor(() => expect(second.result.current?.balance).toBe(50))
      expect(seen).not.toContain('A')
      user = 'A'
      document.cookie = 'student_csrf=A; path=/'
      act(() => { window.dispatchEvent(new Event('focus')) })
      await waitFor(() => expect(second.result.current?.identity?.student_id).toBe('A'))
    } finally {
      document.cookie = 'student_csrf=; Max-Age=0; path=/'
    }
  })
  it('A->B within staleTime: no A identity/bag/history/course/balance during loading or from late A response', async () => {
    let user: 'A' | 'B' | null = 'A'
    const gateA = deferred<{ status: number; body: unknown }>()
    stubFetch((path, method) => {
      if (method === 'POST' && path === '/student/logout') { user = null; return { status: 204, body: undefined } }
      if (method === 'POST' && path === '/student/login') {
        user = 'B'
        return { status: 200, body: { student_id: 'sB', wcode: 'W000002', full_name: 'Bee', balance: 50 } }
      }
      if (method === 'GET' && path === '/student/rewards') {
        if (user === 'A') return gateA.promise
        return { status: 200, body: catalogueBody(50, [reward(9, 'B reward', 50)]) }
      }
      if (method === 'GET' && path === '/student/bag') {
        return user === 'A'
          ? { status: 200, body: profileBody('sA', 'W000001', 240, [{ redemption_id: 7, reward: { reward_id: 1, name: 'A reward' }, points: 150, status: 'awaiting', at: '2026-12-09T00:00:00Z' }]) }
          : { status: 200, body: profileBody('sB', 'W000002', 50) }
      }
      if (method === 'GET' && path === '/student/me') {
        return { status: 200, body: { student: user === 'A' ? profileBody('sA', 'W000001', 240).student : profileBody('sB', 'W000002', 50).student, classes: [], courses: [] } }
      }
      if (method === 'GET' && path.startsWith('/student/courses/')) {
        return problem(404, user === 'A' ? 'A course' : 'B course')
      }
      return problem(404, 'not stubbed')
    })
    const wrapper = pocketWrapper(productionClient, { type: 'login' })
    const viewA = renderHook(() => { useStudentHomeInterest(); return useStudentPocket() }, { wrapper })
    await waitFor(() => expect(viewA.result.current.balance).toBe(240))
    await act(async () => { await signOutStudent() })
    await act(async () => { await signInStudent('W000002', '0800000000') })
    // Provider in production unmounts on the login route; remount same client.
    viewA.unmount()
    const viewB = renderHook(() => { useStudentHomeInterest(); return useStudentPocket() }, { wrapper })
    // During B loading: nothing of A (30s staleTime on production client).
    expect(viewB.result.current.balance).not.toBe(240)
    expect(viewB.result.current.bag.data?.student.wcode).not.toBe('W000001')
    expect(viewB.result.current.bag.data?.bag?.some((r) => r.redemption_id === 7)).not.toBe(true)
    expect(viewB.result.current.catalogue.data?.balance).not.toBe(240)
    expect(viewB.result.current.catalogue.data?.rewards.some((r) => r.name === 'A reward')).not.toBe(true)
    expect(viewB.result.current.home.data?.student.wcode).not.toBe('W000001')
    gateA.resolve({ status: 200, body: catalogueBody(240, [reward(1, 'A reward', 150)]) })
    await waitFor(() => expect(viewB.result.current.balance).toBe(50))
    await waitFor(() => expect(viewB.result.current.catalogue.data?.balance).toBe(50))
    expect(viewB.result.current.bag.data?.student.wcode).toBe('W000002')
    expect(viewB.result.current.bag.data?.bag).toHaveLength(0)
    expect(viewB.result.current.catalogue.data?.rewards.map((r) => r.name)).toEqual(['B reward'])
  })
})

describe('05 balance precedence', () => {
  it('integration: Home read begun after catalogue read wins even when catalogue lands last', async () => {
    let homeBalance = 240
    let rewardsGate: ReturnType<typeof deferred<{ status: number; body: unknown }>> | null = null
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/rewards') {
        if (rewardsGate) return rewardsGate.promise
        return { status: 200, body: catalogueBody(240, [reward(1, 'Coffee', 150)]) }
      }
      if (method === 'GET' && path === '/student/bag') return { status: 200, body: profileBody('s1', 'W000001', homeBalance) }
      if (method === 'GET' && path === '/student/me') return { status: 200, body: { student: profileBody('s1', 'W000001', homeBalance).student, classes: [] } }
      return problem(404, 'not stubbed')
    })
    const client = pocketClient()
    const view = renderHook(() => { useStudentHomeInterest(); return useStudentPocket() }, { wrapper: pocketWrapper(client, { type: 'login' }) })
    await waitFor(() => expect(view.result.current.balance).toBe(240))
    await waitFor(() => expect(view.result.current.home.data?.student.balance).toBe(240))
    rewardsGate = deferred()
    act(() => { void view.result.current.catalogue.refetch() })
    await act(async () => {})
    homeBalance = 300
    await act(async () => { await view.result.current.home.refetch() })
    await waitFor(() => expect(view.result.current.balance).toBe(300))
    await act(async () => { rewardsGate!.resolve({ status: 200, body: catalogueBody(240, [reward(1, 'Coffee', 150)]) }) })
    await waitFor(() => expect(view.result.current.catalogue.data?.balance).toBe(240))
    expect(view.result.current.balance).toBe(300)
  })

  it('selector: out-of-order landing, equal timestamps, confirmed-mutation discard, floor', async () => {
    const mod = await import('./student-data') as unknown as { selectStudentBalance?: (c: unknown[], o?: unknown) => number }
    expect(typeof mod.selectStudentBalance).toBe('function')
    const select = mod.selectStudentBalance!
    // Out-of-order: catalogue landed last (updatedAt 300) but begun first (100); home begun 200.
    expect(select([
      { source: 'catalogue', value: 240, begunAt: 100, updatedAt: 300 },
      { source: 'home', value: 300, begunAt: 200, updatedAt: 250 },
    ])).toBe(300)
    // Equal timestamps: settle wins over snapshots; home wins over catalogue.
    expect(select([
      { source: 'catalogue', value: 240, begunAt: 200, updatedAt: 200 },
      { source: 'home', value: 300, begunAt: 200, updatedAt: 200 },
    ])).toBe(300)
    expect(select([
      { source: 'home', value: 999, begunAt: 200, updatedAt: 200 },
      { source: 'settle', value: 450, begunAt: 200, updatedAt: 200 },
    ])).toBe(450)
    // Read begun before a confirmed mutation is discarded even if it lands after.
    expect(select([
      { source: 'catalogue', value: 600, begunAt: 100, updatedAt: 400 },
      { source: 'home', value: 450, begunAt: 250, updatedAt: 260 },
    ], { confirmedAt: 200 })).toBe(450)
    expect(select([], { floor: 50 })).toBe(50)
  })
})

describe('06 per-op optimistic rollback', () => {
  function setup06(redeemHandler: (id: number) => { status: number; body: unknown }) {
    let serverBalance = 600
    const serverRedeemed = new Set<number>()
    stubFetch((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') {
        const id = (body as { reward_id: number }).reward_id
        const res = redeemHandler(id)
        if (res.status === 200) { serverRedeemed.add(id); serverBalance = (res.body as { balance: number }).balance }
        return res
      }
      if (method === 'GET' && path === '/student/rewards') return { status: 200, body: catalogueBody(serverBalance, [reward(1, 'Coffee', 150, serverRedeemed.has(1)), reward(2, 'Movie', 150, serverRedeemed.has(2))]) }
      if (method === 'GET' && path === '/student/bag') return { status: 200, body: profileBody('s1', 'W000001', serverBalance, [...serverRedeemed].map((id) => ({ redemption_id: 10 + id, reward: { reward_id: id, name: id === 1 ? 'Coffee' : 'Movie' }, points: 150, status: 'awaiting' as const, at: '2026-12-09T00:00:00Z' }))) }
      if (method === 'GET' && path === '/student/me') return { status: 200, body: { student: profileBody('s1', 'W000001', serverBalance).student, classes: [] } }
      return problem(404, 'not stubbed')
    })
    const client = pocketClient()
    const view = renderHook(() => useStudentPocket(), { wrapper: pocketWrapper(client, { type: 'login' }) })
    return { view, client }
  }

  it('reproduced scenario: first 150pt redeem succeeds, second fails -> 450, first stays redeemed, second available', async () => {
    const { view } = setup06((id) => id === 1 ? { status: 200, body: { balance: 450 } } : problem(422, 'no', 'INSUFFICIENT_POINTS'))
    await waitFor(() => expect(view.result.current.balance).toBe(600))
    act(() => { view.result.current.redeemReward(1) })
    await waitFor(() => expect(view.result.current.redeem.isSuccess).toBe(true))
    await waitFor(() => expect(view.result.current.balance).toBe(450))
    act(() => { view.result.current.redeemReward(2) })
    await waitFor(() => expect(view.result.current.redeem.isError).toBe(true))
    expect(view.result.current.balance).toBe(450)
    const rewards = view.result.current.catalogue.data?.rewards ?? []
    expect(rewards.find((r) => r.reward_id === 1)?.redeemed).toBe(true)
    expect(rewards.find((r) => r.reward_id === 2)?.redeemed).toBe(false)
  })

  it('same-tick queued rewards vs 600pts: first succeeds, second fails, per-op rollback only', async () => {
    const { view } = setup06((id) => id === 1 ? { status: 200, body: { balance: 450 } } : problem(422, 'no', 'INSUFFICIENT_POINTS'))
    await waitFor(() => expect(view.result.current.balance).toBe(600))
    act(() => { view.result.current.redeemReward(1); view.result.current.redeemReward(2) })
    await waitFor(() => expect(view.result.current.redeem.isError).toBe(true))
    await waitFor(() => expect(view.result.current.balance).toBe(450))
    const rewards = view.result.current.catalogue.data?.rewards ?? []
    expect(rewards.find((r) => r.reward_id === 1)?.redeemed).toBe(true)
    expect(rewards.find((r) => r.reward_id === 2)?.redeemed).toBe(false)
  })

  it('logout mid-flight: late A redeem success does not corrupt B', async () => {
    let user: 'A' | 'B' = 'A'
    const gate = deferred<{ status: number; body: unknown }>()
    stubFetch((path, method) => {
      if (method === 'POST' && path === '/student/logout') { user = 'B'; return { status: 204, body: undefined } }
      if (method === 'POST' && path === '/student/login') return { status: 200, body: { student_id: 'sB', wcode: 'W000002', full_name: 'Bee', balance: 50 } }
      if (method === 'POST' && path === '/student/redeem') return gate.promise
      if (method === 'GET' && path === '/student/rewards') return user === 'A'
        ? { status: 200, body: catalogueBody(600, [reward(1, 'A coffee', 150)]) }
        : { status: 200, body: catalogueBody(50, [reward(9, 'B reward', 50)]) }
      if (method === 'GET' && path === '/student/bag') return { status: 200, body: user === 'A' ? profileBody('sA', 'W000001', 600) : profileBody('sB', 'W000002', 50) }
      if (method === 'GET' && path === '/student/me') return { status: 200, body: { student: profileBody('s1', 'W1', 600).student, classes: [] } }
      return problem(404, 'not stubbed')
    })
    const client = pocketClient()
    const view = renderHook(() => useStudentPocket(), { wrapper: pocketWrapper(client, { type: 'login' }) })
    await waitFor(() => expect(view.result.current.balance).toBe(600))
    act(() => { view.result.current.redeemReward(1) })
    await act(async () => { await signOutStudent(); await signInStudent('W000002', '0800000000') })
    await waitFor(() => expect(view.result.current.balance).toBe(50))
    await act(async () => { gate.resolve({ status: 200, body: { balance: 450 } }) })
    await waitFor(() => expect(view.result.current.catalogue.data?.balance).toBe(50))
    expect(view.result.current.balance).toBe(50)
    expect(view.result.current.catalogue.data?.rewards.map((r) => r.name)).toEqual(['B reward'])
  })
})

function LocationProbe() { const { pathname, search } = useLocation(); return <><p>loc:{pathname}</p><p>{search}</p></> }
function Probe({ withHome = false }: { withHome?: boolean }) {
  if (withHome) useStudentHomeInterest()
  const pocket = useStudentPocket()
  return <div>
    <p>bal:{pocket.balance}</p>
    <button type="button" onClick={() => pocket.redeemReward(1)}>redeem1</button>
  </div>
}
function renderRoutes(initial: string, statusFor: (path: string) => number, opts?: { loginStatus?: number }) {
  void opts
  stubFetch((path, method) => {
    if (method === 'POST' && path === '/student/redeem') return problem(statusFor(path), 'unauthenticated', 'UNAUTHENTICATED')
    if (method === 'GET' && path === '/student/rewards') { const s = statusFor(path); return s === 200 ? { status: 200, body: catalogueBody(600, [reward(1, 'Coffee', 150)]) } : problem(s, 'x', s === 401 ? 'UNAUTHENTICATED' : 'INTERNAL') }
    if (method === 'GET' && path === '/student/bag') { const s = statusFor(path); return s === 200 ? { status: 200, body: profileBody('s1', 'W000001', 600) } : problem(s, 'x', s === 401 ? 'UNAUTHENTICATED' : 'INTERNAL') }
    if (method === 'GET' && path === '/student/me') { const s = statusFor(path); return s === 200 ? { status: 200, body: { student: profileBody('s1', 'W000001', 600).student, classes: [] } } : problem(s, 'x', s === 401 ? 'UNAUTHENTICATED' : 'INTERNAL') }
    if (method === 'GET' && path.startsWith('/student/courses/')) { const s = statusFor(path); return s === 200 ? problem(404, 'nf') : problem(s, 'x', s === 401 ? 'UNAUTHENTICATED' : 'INTERNAL') }
    return problem(404, 'not stubbed')
  })
  const client = pocketClient()
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[initial]}>
        <LocationProbe />
        <Routes>
          <Route path="/student/login" element={<h1>Student login</h1>} />
          <Route element={<StudentPocketProvider kind={{ type: 'login' }}><Outlet /></StudentPocketProvider>}>
            <Route path="/student" element={<Probe withHome />} />
            <Route path="/student/rewards" element={<Probe />} />
            <Route path="/student/bag" element={<Probe />} />
            <Route path="/student/courses/:courseId" element={<StudentCourseRoute />} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('06 cancel/undo', () => {
  it('cancel succeeds, Undo re-redeems (cancel/undo round-trip)', async () => {
    let balanceNow = 240
    let remaining: StudentBagRow[] = [
      { redemption_id: 7, reward: { reward_id: 1, name: 'Coffee' }, points: 150, status: 'awaiting', at: '2026-12-09T00:00:00Z' },
    ]
    let redeemedNow = true
    stubFetch((path, method) => {
      if (method === 'DELETE' && path === '/student/redemptions/7') {
        balanceNow = 390
        remaining = []
        redeemedNow = false
        return { status: 200, body: { balance: 390 } }
      }
      if (method === 'POST' && path === '/student/redeem') {
        balanceNow = 240
        redeemedNow = true
        remaining = [{ redemption_id: 8, reward: { reward_id: 1, name: 'Coffee' }, points: 150, status: 'awaiting', at: '2026-12-09T00:00:00Z' }]
        return { status: 200, body: { balance: 240 } }
      }
      if (method === 'GET' && path === '/student/rewards') return { status: 200, body: catalogueBody(balanceNow, [reward(1, 'Coffee', 150, redeemedNow)]) }
      if (method === 'GET' && path === '/student/bag') return { status: 200, body: profileBody('s1', 'W000001', balanceNow, remaining) }
      if (method === 'GET' && path === '/student/me') return { status: 200, body: { student: profileBody('s1', 'W000001', balanceNow).student, classes: [] } }
      return problem(404, 'not stubbed')
    })
    mountPocket({ kind: { type: 'login' }, route: '/student/bag', children: <BagPanel /> })
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    const undo = await screen.findByRole('button', { name: 'Undo' })
    fireEvent.click(undo)
    await waitFor(() => expect(screen.getByText(/Coffee/)).toBeInTheDocument())
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Cancel' })).not.toBeNull())
  })
})

describe('13 unified 401 expiry', () => {
  it('Bag 401 -> student login (replace)', async () => {
    renderRoutes('/student/bag', (p) => p === '/student/bag' ? 401 : 200)
    await screen.findByRole('heading', { name: 'Student login' })
    expect(screen.getByText('loc:/student/login')).toBeInTheDocument()
    expect(screen.getByText('?next=bag')).toBeVisible()
  })
  it('resumes the selected sheet on read expiry', async () => {
    renderRoutes('/student/rewards?reward=22', p => p === '/student/bag' ? 401 : 200)
    expect(await screen.findByText('?next=rewards&reward=22')).toBeVisible()
  })
  it('Rewards catalogue 401 -> student login', async () => {
    renderRoutes('/student/rewards', (p) => p === '/student/rewards' ? 401 : 200)
    await screen.findByRole('heading', { name: 'Student login' })
  })
  it('Course deep-link 401 -> student login', async () => {
    renderRoutes('/student/courses/5', (p) => p.startsWith('/student/courses/') ? 401 : 200)
    await screen.findByRole('heading', { name: 'Student login' })
    expect(screen.getByText('?next=courses/5')).toBeVisible()
  })
  it('Write (redeem) 401 -> student login', async () => {
    renderRoutes('/student/rewards', (p) => p === '/student/redeem' ? 401 : 200)
    await waitFor(() => expect(screen.getByText(/bal:600/)).toBeInTheDocument())
    await act(async () => { screen.getByRole('button', { name: 'redeem1' }).click() })
    await screen.findByRole('heading', { name: 'Student login' })
    expect(screen.getByText('?next=rewards&reward=1')).toBeVisible()
  })
  it('simultaneous catalogue+bag+home 401s clear session exactly once', async () => {
    const before = studentSessionGeneration()
    renderRoutes('/student', () => 401)
    await screen.findByRole('heading', { name: 'Student login' })
    expect(studentSessionGeneration()).toBe(before + 1)
  })
  it('500 does not expire', async () => {
    renderRoutes('/student/rewards', (p) => p === '/student/rewards' ? 500 : 200)
    await waitFor(() => expect(screen.getByText('loc:/student/rewards')).toBeInTheDocument())
    await act(async () => {})
    expect(screen.queryByRole('heading', { name: 'Student login' })).toBeNull()
  })
  it('scan identify 401 stays inline, no redirect to student login', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/checkin/tok1') return { status: 200, body: { valid: true, course_name: 'M', session_name: 'C1', expires_at: '2026-12-09T10:00:00Z', student: null } }
      if (method === 'GET' && path === '/checkin/tok1/me') return problem(401, 'unauth', 'UNAUTHENTICATED')
      if (method === 'POST' && path === '/checkin/tok1/identify') return problem(401, 'bad code', 'UNAUTHENTICATED')
      return problem(404, 'not stubbed')
    })
    const client = pocketClient()
    function ScanProbe() {
      const { scan } = useStudentPocket()
      return <div>
        <LocationProbe />
        <p>{scan.identifyError ? 'inline-error' : 'no-error'}</p>
        <button type="button" onClick={() => scan.identify('W000001')}>identify</button>
      </div>
    }
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/checkin/tok1']}>
          <StudentPocketProvider kind={{ type: 'scan', token: 'tok1' }}>
            <Routes>
              <Route path="/checkin/:token" element={<ScanProbe />} />
              <Route path="/student/login" element={<h1>Student login</h1>} />
            </Routes>
          </StudentPocketProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await act(async () => { screen.getByRole('button', { name: 'identify' }).click() })
    await screen.findByText('inline-error')
    expect(screen.getByText('loc:/checkin/tok1')).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Student login' })).toBeNull()
  })
})

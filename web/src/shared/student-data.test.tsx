import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { useStudentData, type StudentSurface } from './student-data'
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
    months: [],
    month: '',
    entries: [],
    bag,
  }
}

function wrapper(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  )
}

function setup(
  handler: (path: string, method: string, body: unknown) => { status: number; body: unknown },
) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const { calls } = stubFetch(handler)
  const view = renderHook(() => useStudentData(SURFACE), { wrapper: wrapper(client) })
  return { client, calls, view }
}

const okReads =
  (balance: number, bag: StudentBagRow[]) =>
  (path: string, method: string, _body: unknown) => {
    if (method === 'GET' && path === '/student/rewards') return { status: 200, body: catalogue(balance) }
    if (method === 'GET' && path === '/student/bag') return { status: 200, body: profile(balance, bag) }
    if (method === 'GET' && path === '/student/me')
      return { status: 200, body: { student: profile(balance, bag).student, classes: [] } }
    return problem(404, 'not stubbed')
  }

describe('useStudentData redeem', () => {
  it('serializes a double-tap into one spend', async () => {
    const { calls, view } = setup((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return { status: 200, body: { balance: 90 } }
      return okReads(240, [])(path, method, body)
    })
    await act(async () => {
      await view.result.current.catalogue.refetch()
    })
    act(() => {
      view.result.current.redeemReward(1)
      view.result.current.redeemReward(1)
    })
    await waitFor(() => expect(view.result.current.redeem.isSuccess).toBe(true))
    const spends = calls.filter((c) => c.path === '/student/redeem')
    expect(spends).toHaveLength(1)
    await waitFor(() => expect(view.result.current.balance).toBe(90))
  })

  it('rolls back balance and row when the spend is refused', async () => {
    const { view } = setup((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem')
        return problem(422, 'คะแนนไม่พอ', 'INSUFFICIENT_POINTS')
      return okReads(240, [])(path, method, body)
    })
    await act(async () => {
      await view.result.current.catalogue.refetch()
    })
    act(() => {
      view.result.current.redeemReward(1)
    })
    await waitFor(() => expect(view.result.current.redeem.isError).toBe(true))
    expect(view.result.current.balance).toBe(240)
    expect(view.result.current.catalogue.data?.rewards[0]?.redeemed).toBe(false)
  })
})

describe('useStudentData cancel', () => {
  it('removes optimistically and refunds the balance', async () => {
    let balanceNow = 240
    const { view } = setup((path, method, body) => {
      if (method === 'DELETE') {
        balanceNow = 390
        return { status: 200, body: { balance: 390 } }
      }
      if (method === 'POST' && path === '/student/redeem') return { status: 200, body: { balance: 240 } }
      return okReads(balanceNow, [bagRow])(path, method, body)
    })
    await act(async () => {
      await view.result.current.bag.refetch()
    })
    act(() => {
      view.result.current.cancel.mutate(bagRow)
    })
    await waitFor(() => expect(view.result.current.cancel.isSuccess).toBe(true))
    expect(view.result.current.bag.data?.bag).toHaveLength(0)
    expect(view.result.current.balance).toBe(390)
  })

  it('restores the card when the cancel fails', async () => {
    const { view } = setup((path, method, body) => {
      if (method === 'DELETE') return problem(409, 'รับไปแล้ว ยกเลิกไม่ได้', 'CONFLICT')
      return okReads(240, [bagRow])(path, method, body)
    })
    await act(async () => {
      await view.result.current.bag.refetch()
    })
    act(() => {
      view.result.current.cancel.mutate(bagRow)
    })
    await waitFor(() => expect(view.result.current.cancel.isError).toBe(true))
    expect(view.result.current.bag.data?.bag).toHaveLength(1)
    expect(view.result.current.balance).toBe(240)
  })
})

describe('useStudentData checkInClass', () => {
  it('refreshes the catalogue balance after a home check-in award', async () => {
    let balanceNow = 0
    const homeBody = (checkedIn: boolean) => ({
      student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: balanceNow },
      classes: [
        { session_id: 3, session_name: 'สัปดาห์นี้', course_id: 1, course_name: 'English', status: 'live', points: 10, checked_in: checkedIn, points_earned: checkedIn ? 10 : 0, can_check_in: true },
      ],
    })
    let checkedIn = false
    const { view } = setup((path, method, _body) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: homeBody(checkedIn) }
      if (method === 'GET' && path === '/student/rewards') return { status: 200, body: catalogue(balanceNow) }
      if (method === 'GET' && path === '/student/bag') return { status: 200, body: profile(balanceNow, []) }
      if (method === 'POST' && path === '/student/classes/3/checkin') {
        checkedIn = true
        balanceNow = 10
        return { status: 201, body: { already: false, student: profile(10, []).student, points: { awarded: 10, balance: 10, campaign_name: 'cup' }, checked_in: true } }
      }
      return problem(404, 'not stubbed')
    })
    await act(async () => {
      await view.result.current.catalogue.refetch()
      await view.result.current.home.refetch()
    })
    expect(view.result.current.balance).toBe(0)
    act(() => {
      view.result.current.checkInClass.mutate(3)
    })
    await waitFor(() => expect(view.result.current.checkInClass.isSuccess).toBe(true))
    await waitFor(() => expect(view.result.current.balance).toBe(10))
    await waitFor(() => expect(view.result.current.home.data?.classes[0]?.checked_in).toBe(true))
  })
})

import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { pocketClient, pocketWrapper } from '../test/mount-pocket'
import { useStudentHomeInterest, useStudentPocket } from './student-data'
import type { StudentBagRow, StudentCatalogue, StudentProfile } from './api/types'

const catalogue = (balance: number): StudentCatalogue => ({
  balance,
  rewards: [
    { reward_id: 1, name: 'บัตรกาแฟ', description: 'กาแฟ 100 บาท', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false },
    { reward_id: 2, name: 'บัตรหนัง', points: 300, ends_on: '2027-01-01', redeemed: false, insufficient_point: true },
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

function setup(
  handler: (
    path: string,
    method: string,
    body: unknown,
  ) => { status: number; body: unknown } | Promise<{ status: number; body: unknown }>,
) {
  const client = pocketClient()
  const { calls } = stubFetch(handler)
  const view = renderHook(() => useStudentPocket(), {
    wrapper: pocketWrapper(client, { type: 'login' }),
  })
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

describe('useStudentPocket redeem', () => {
  it('serializes a double-tap into one spend', async () => {
    // Server-consistent stub: once the spend commits, reads return the
    // committed balance (the drain reconcile refetches them).
    let balanceNow = 240
    const { calls, view } = setup((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') {
        balanceNow = 90
        return { status: 200, body: { balance: 90 } }
      }
      return okReads(balanceNow, [])(path, method, body)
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

describe('useStudentPocket cancel', () => {
  it('removes optimistically and refunds the balance', async () => {
    let balanceNow = 240
    let remaining = [bagRow]
    const { view } = setup((path, method, body) => {
      if (method === 'DELETE') {
        balanceNow = 390
        remaining = []
        return { status: 200, body: { balance: 390 } }
      }
      if (method === 'POST' && path === '/student/redeem') return { status: 200, body: { balance: 240 } }
      return okReads(balanceNow, remaining)(path, method, body)
    })
    await act(async () => {
      await view.result.current.bag.refetch()
    })
    act(() => {
      view.result.current.cancelRedemption(bagRow)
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
      view.result.current.cancelRedemption(bagRow)
    })
    await waitFor(() => expect(view.result.current.cancel.isError).toBe(true))
    expect(view.result.current.bag.data?.bag).toHaveLength(1)
    expect(view.result.current.balance).toBe(240)
  })
})
describe('useStudentPocket balance', () => {
  it('falls back to the bag balance when the catalogue fails', async () => {
    const { view } = setup((path, method, body) => {
      if (method === 'GET' && path === '/student/rewards') return problem(500, 'boom')
      return okReads(240, [])(path, method, body)
    })
    await waitFor(() => expect(view.result.current.balance).toBe(240))
  })

  it('recomputes the nearest reward against the live balance during a pending spend', async () => {
    let release!: (v: { status: number; body: unknown }) => void
    const gate = new Promise<{ status: number; body: unknown }>((res) => {
      release = res
    })
    const { view } = setup((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return gate
      if (method === 'GET' && path === '/student/rewards')
        return {
          status: 200,
          body: {
            balance: 200,
            rewards: [
              { reward_id: 1, name: 'A', points: 100, ends_on: '2027-01-01', redeemed: false, insufficient_point: false },
              { reward_id: 2, name: 'B', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false },
            ],
          },
        }
      return okReads(200, [])(path, method, body)
    })
    await act(async () => {
      await view.result.current.catalogue.refetch()
    })
    expect(view.result.current.nearestReward).toBeNull()
    act(() => {
      view.result.current.redeemReward(1)
    })
    await waitFor(() => expect(view.result.current.nearestReward?.name).toBe('B'))
    release({ status: 200, body: { balance: 100 } })
    await waitFor(() => expect(view.result.current.redeem.isSuccess).toBe(true))
  })

  it('does not fetch Home until a consumer registers interest', async () => {
    const client = pocketClient()
    const { calls } = stubFetch((path, method, body) => okReads(240, [])(path, method, body))
    const view = renderHook(
      () => {
        useStudentHomeInterest()
        return useStudentPocket()
      },
      { wrapper: pocketWrapper(client, { type: 'login' }) },
    )
    await waitFor(() => expect(view.result.current.home.data?.student.balance).toBe(240))
    expect(calls.some((c) => c.path === '/student/me')).toBe(true)
  })
})

describe('useStudentPocket scan kind', () => {
  it('holds catalogue/bag until identity is proven, then identifies and loads', async () => {
    let identified = false
    const client = pocketClient()
    const { calls } = stubFetch((path, method, _body) => {
      if (method === 'GET' && path === '/checkin/tok1')
        return {
          status: 200,
          body: { valid: true, course_name: 'Maths', session_name: 'Class 1', expires_at: '2026-12-09T10:00:00Z', student: null },
        }
      if (method === 'GET' && path === '/checkin/tok1/me' && !identified)
        return problem(401, 'unauthenticated', 'UNAUTHENTICATED')
      if (method === 'POST' && path === '/checkin/tok1/identify') {
        identified = true
        return { status: 200, body: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: 240 } }
      }
      if (method === 'GET' && path === '/checkin/tok1/rewards') return { status: 200, body: catalogue(240) }
      if (method === 'GET' && path === '/checkin/tok1/me') return { status: 200, body: profile(240, []) }
      return problem(404, 'not stubbed')
    })
    const view = renderHook(() => useStudentPocket(), {
      wrapper: pocketWrapper(client, { type: 'scan', token: 'tok1' }),
    })
    await waitFor(() => expect(view.result.current.scan.info.isSuccess).toBe(true))
    expect(calls.some((c) => c.path === '/checkin/tok1/rewards')).toBe(false)
    act(() => {
      view.result.current.scan.identify('w000001')
    })
    await waitFor(() => expect(view.result.current.scan.student?.wcode).toBe('W000001'))
    await waitFor(() => expect(view.result.current.catalogue.data?.balance).toBe(240))
    expect(calls.some((c) => c.method === 'POST' && c.path === '/checkin/tok1/identify')).toBe(true)
  })
})

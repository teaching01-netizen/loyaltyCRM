import { fireEvent, render, screen, waitFor } from '@testing-library/react'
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
  balance: 240,
  per_class_points: 10,
  rewards: [
    { reward_id: 1, name: 'บัตรกาแฟ', description: 'กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน', image_url: '', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false, classes_away: 0 },
    { reward_id: 2, name: 'บัตรหนัง', description: '', image_url: '', points: 300, ends_on: '2027-01-01', redeemed: false, insufficient_point: true, classes_away: 2 },
  ],
}

const ROW: StudentBagRow = {
  redemption_id: 7,
  reward: { reward_id: 1, name: 'บัตรกาแฟ' },
  points: 150,
  status: 'awaiting',
  at: '2026-12-09T00:00:00Z',
}

function ui(children: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        {children}
        <SnackbarViewport />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function reads(balance: number, bag: StudentBagRow[]) {
  return (path: string, method: string, _body: unknown) => {
    if (method === 'GET' && path === '/student/rewards') return { status: 200, body: { ...CATALOGUE, balance } }
    if (method === 'GET' && path === '/student/bag')
      return { status: 200, body: { student: { student_id: 's1', wcode: 'W1', full_name: 'T', balance }, months: [], month: '', entries: [], bag } }
    if (method === 'GET' && path === '/student/me')
      return { status: 200, body: { student: { student_id: 's1', wcode: 'W1', full_name: 'T', balance }, classes: [] } }
    return problem(404, 'not stubbed')
  }
}

describe('RewardsPanel', () => {
  it('only the tapped reward goes pending', async () => {
    let release!: (v: { status: number; body: unknown }) => void
    const gate = new Promise<{ status: number; body: unknown }>((res) => {
      release = res
    })
    stubFetch((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return gate
      return reads(240, [])(path, method, body)
    })
    ui(<RewardsPanel surface={SURFACE} />)
    const first = await screen.findByRole('button', { name: 'แลก' })
    fireEvent.click(first)
    expect(await screen.findByText('กำลังจอง…')).toBeInTheDocument()
    release({ status: 200, body: { balance: 90 } })
    await waitFor(() => expect(screen.queryByText('กำลังจอง…')).not.toBeInTheDocument())
  })

  it('shows points missing, never classes away, when the server sends a class count', async () => {
    stubFetch(reads(240, []))
    ui(<RewardsPanel surface={SURFACE} />)
    expect(await screen.findByText('ขาดอีก 60 คะแนน')).toBeInTheDocument()
    expect(screen.queryByText(/อีก 2 คลาส/)).not.toBeInTheDocument()
  })
  it('opens the detail sheet and returns focus to the row', async () => {
    stubFetch(reads(240, []))
    ui(<RewardsPanel surface={SURFACE} />)
    const row = await screen.findByRole('button', { name: /ดูรายละเอียด บัตรกาแฟ/ })
    row.focus()
    fireEvent.click(row)
    expect(await screen.findByText('กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน')).toBeInTheDocument()
    expect(screen.getByText(/คงเหลือ/)).toHaveTextContent('90')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() =>
      expect(screen.queryByText('กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน')).not.toBeInTheDocument(),
    )
    await waitFor(() => expect(document.activeElement).toBe(row))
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

  it('undo from the snackbar re-redeems the reward', async () => {
    const { calls } = stubFetch((path, method, body) => {
      if (method === 'DELETE') return { status: 200, body: { balance: 390 } }
      if (method === 'POST' && path === '/student/redeem') return { status: 200, body: { balance: 240 } }
      // Truthful catalogue: the reward has a bag row, so it reads redeemed
      // until the cancel settles. The undo must still get through.
      if (method === 'GET' && path === '/student/rewards')
        return { status: 200, body: { ...CATALOGUE, rewards: CATALOGUE.rewards.map((r) => r.reward_id === 1 ? { ...r, redeemed: true } : r) } }
      return reads(240, [ROW])(path, method, body)
    })
    ui(<BagPanel surface={SURFACE} />)
    fireEvent.click(await screen.findByRole('button', { name: 'ยกเลิก' }))
    const undo = await screen.findByRole('button', { name: 'เลิกทำ' })
    fireEvent.click(undo)
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'POST' && c.path === '/student/redeem')).toBe(true),
    )
  })
})
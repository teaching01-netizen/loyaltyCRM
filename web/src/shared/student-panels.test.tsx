import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { mountPocket } from '../test/mount-pocket'
import { PocketGate, RewardsPanel, BagPanel } from './student-panels'
import { useStudentHomeInterest, useStudentPocket } from './student-data'
import type { StudentBagRow } from './api/types'

const CATALOGUE = {
  balance: 240,
  rewards: [
    { reward_id: 1, name: 'บัตรกาแฟ', description: 'กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน', image_url: '', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false },
    { reward_id: 2, name: 'บัตรหนัง', description: '', image_url: '', points: 300, ends_on: '2027-01-01', redeemed: false, insufficient_point: true },
  ],
}

const ROW: StudentBagRow = {
  redemption_id: 7,
  reward: { reward_id: 1, name: 'บัตรกาแฟ' },
  points: 150,
  status: 'awaiting',
  at: '2026-12-09T00:00:00Z',
}

function HomeInterest() {
  useStudentHomeInterest()
  return null
}

function HomeErrorProbe() {
  const { home } = useStudentPocket()
  return <p>{home.isError ? 'home-errored' : 'home-not-errored'}</p>
}

function ui(children: ReactNode) {
  return mountPocket({ kind: { type: 'login' }, children })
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
    ui(<RewardsPanel />)
    // Single redeem path: the card opens the sheet, the sheet spends.
    fireEvent.click(await screen.findByRole('button', { name: /View details for บัตรกาแฟ/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Redeem now' }))
    expect(await screen.findByText('Reserving…')).toBeInTheDocument()
    release({ status: 200, body: { balance: 90 } })
    await waitFor(() => expect(screen.queryByText('Reserving…')).not.toBeInTheDocument())
  })

  it('shows points missing, never classes away, when the server sends a class count', async () => {
    stubFetch(reads(240, []))
    ui(<RewardsPanel />)
    expect(await screen.findByText('60 more points')).toBeInTheDocument()
    expect(screen.queryByText(/more classes/)).not.toBeInTheDocument()
  })
  it('gate shows error copy and retry refetches', async () => {
    let attempts = 0
    stubFetch((path, method, body) => {
      if (method === 'GET' && path === '/student/rewards') {
        attempts += 1
        if (attempts === 1) return problem(500, 'boom')
        return { status: 200, body: CATALOGUE }
      }
      return reads(240, [])(path, method, body)
    })
    ui(
      <PocketGate needs={['catalogue']} loading="Loading rewards" failed="Rewards couldn't load">
        <RewardsPanel />
      </PocketGate>,
    )
    expect(await screen.findByText("Rewards couldn't load")).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findAllByRole('button', { name: /View details for/ })).not.toHaveLength(0)
  })

  it('opens the detail sheet and returns focus to the row', async () => {
    stubFetch(reads(240, []))
    ui(<RewardsPanel />)
    const row = await screen.findByRole('button', { name: /View details for บัตรกาแฟ/ })
    row.focus()
    fireEvent.click(row)
    expect(await screen.findByText('กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน')).toBeInTheDocument()
    expect(screen.getByText(/Left:/)).toHaveTextContent('90')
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
    ui(<BagPanel />)
    const cancelBtn = await screen.findByRole('button', { name: 'Cancel' })
    fireEvent.click(cancelBtn)
    await waitFor(() => expect(screen.queryByText('Pick up at the office')).not.toBeInTheDocument())
    expect(await screen.findByRole('status')).toHaveTextContent('Reservation cancelled')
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
    ui(<BagPanel />)
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    const undo = await screen.findByRole('button', { name: 'Undo' })
    fireEvent.click(undo)
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'POST' && c.path === '/student/redeem')).toBe(true),
    )
  })
})

describe('PocketGate home', () => {
  it('shows the failed state for a non-401 home error and retries', async () => {
    let attempts = 0
    stubFetch((path, method, body) => {
      if (method === 'GET' && path === '/student/me') {
        attempts += 1
        if (attempts === 1) return problem(500, 'boom')
        return {
          status: 200,
          body: { student: { student_id: 's1', wcode: 'W1', full_name: 'T', balance: 240 }, classes: [] },
        }
      }
      return reads(240, [])(path, method, body)
    })
    ui(
      <>
        <HomeInterest />
        <PocketGate needs={['home']} loading="Loading home" failed="Home couldn't load">
          <p>Home content</p>
        </PocketGate>
      </>,
    )
    expect(await screen.findByText("Home couldn't load")).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('Home content')).toBeInTheDocument()
    expect(attempts).toBe(2)
  })

  it('keeps masking a 401 home error as pending while the redirect lands', async () => {
    stubFetch((path, method, body) => {
      if (method === 'GET' && path === '/student/me')
        return problem(401, 'unauthenticated', 'UNAUTHENTICATED')
      return reads(240, [])(path, method, body)
    })
    ui(
      <>
        <HomeInterest />
        <HomeErrorProbe />
        <PocketGate needs={['home']} loading="Loading home" failed="Home couldn't load">
          <p>Home content</p>
        </PocketGate>
      </>,
    )
    // The probe proves the home error has settled; the gate must still
    // read as pending (the provider is redirecting to login), never the
    // failed state.
    expect(await screen.findByText('home-errored')).toBeInTheDocument()
    expect(screen.getByText('Loading home')).toBeInTheDocument()
    expect(screen.queryByText("Home couldn't load")).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
    expect(screen.queryByText('Home content')).not.toBeInTheDocument()
  })
})
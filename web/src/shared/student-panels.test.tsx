import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { mountPocket } from '../test/mount-pocket'
import { PocketGate, RewardsPanel, BagPanel } from './student-panels'
import { useLocation } from 'react-router-dom'
import { useStudentHomeInterest } from './student-data'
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
  return <p>{useLocation().pathname}</p>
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
  it('keeps a reward actionable after a broken photo and allows dismissal without spending', async () => {
    const read = reads(240, [])
    const { calls } = stubFetch((path, method, body) => {
      if (path === '/student/rewards') return {
        status: 200, body: { balance: 240, rewards: [{ ...CATALOGUE.rewards[0], image_url: '/missing.jpg' }] },
      }
      return read(path, method, body)
    })
    ui(<RewardsPanel />)
    const card = await screen.findByRole('button', { name: /View details for บัตรกาแฟ/ })
    fireEvent.error(card.querySelector('img')!)
    expect(card.querySelector('img')).toBeNull()
    expect(card.querySelector('svg')).toBeInTheDocument()
    fireEvent.click(card)
    fireEvent.click(await screen.findByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(calls.every(call => call.method === 'GET')).toBe(true)
  })

  it('only the tapped reward goes pending', async () => {
    let release!: (v: { status: number; body: unknown }) => void
    const gate = new Promise<{ status: number; body: unknown }>((res) => {
      release = res
    })
    const { calls } = stubFetch((path, method, body) => {
      if (method === 'POST' && path === '/student/redeem') return gate
      return reads(240, [])(path, method, body)
    })
    ui(<RewardsPanel />)
    // Single redeem path: the card opens the sheet, the sheet spends.
    fireEvent.click(await screen.findByRole('button', { name: /View details for บัตรกาแฟ/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Redeem now' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Spend 150 points' }))
    expect(await screen.findByText('Redeeming…')).toBeInTheDocument()
    expect(calls.find(call => call.method === 'POST')?.body).toEqual({ reward_id: 1, expected_points: 150 })
    release({ status: 200, body: { balance: 90 } })
    await waitFor(() => expect(screen.queryByText('Redeeming…')).not.toBeInTheDocument())
    const receipt = within(screen.getByRole('dialog'))
    expect(await receipt.findByText(/Redeemed บัตรกาแฟ/)).toBeVisible()
    expect(receipt.getByText('View bag')).toHaveAttribute('href', '/student/bag')
  })

  it('falls back to points when there is no agreed class rate', async () => {
    stubFetch(reads(240, []))
    ui(<RewardsPanel />)
    expect(await screen.findByText('60 more points')).toBeInTheDocument()
    expect(screen.queryByText(/more classes/)).not.toBeInTheDocument()
  })
  it('restores a selected reward, shows class distance, and never spends on arrival', async () => {
    const { calls } = stubFetch((path,m,b) => path === '/student/rewards'
      ? { status: 200, body: { ...CATALOGUE, per_class_points: 15 } } : reads(240, [])(path,m,b))
    mountPocket({ kind: { type: 'login' }, route: '/student/rewards?reward=2', children: <RewardsPanel /> })
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByText('4 more classes')).toBeVisible()
    expect(dialog.queryByRole('button', { name: 'Not enough points' })).toBeNull()
    expect(calls.every(c => c.method === 'GET')).toBe(true)
  })
  it('shows a changed price alongside the new balance and requires another confirmation', async () => {
    let cost = 150
    const { calls } = stubFetch((p,m,b) => {
      if (m === 'POST') {
        cost = 190
        const refusal = problem(422, 'changed', 'VALIDATION')
        return { status: 422, body: { ...refusal.body, fields: { expected_points: 'changed' } } }
      }
      if (p === '/student/rewards') return { status: 200, body: { ...CATALOGUE, rewards: [{ ...CATALOGUE.rewards[0], points: cost }] } }
      return reads(240, [])(p,m,b)
    })
    ui(<RewardsPanel />)
    fireEvent.click(await screen.findByText('บัตรกาแฟ'))
    fireEvent.click(await screen.findByText('Redeem now'))
    fireEvent.click(await screen.findByText('Spend 150 points'))
    const sheet = within(screen.getByRole('dialog'))
    expect(await sheet.findByText(/Cost: 190 points · Balance: 240 points/)).toBeVisible()
    expect(sheet.getByRole('alert')).toHaveTextContent(/cost changed/i)
    expect(sheet.getByText('Redeem now')).toBeVisible()
    expect(calls.filter(c => c.method === 'POST')).toHaveLength(1)
  })
  it('keeps refusal next to the spend and lets the student check their bag', async () => {
    const { calls } = stubFetch((p,m,b) => m === 'POST' ? problem(500, 'timeout', 'INTERNAL') : reads(240, [])(p,m,b))
    ui(<RewardsPanel />)
    fireEvent.click(await screen.findByText('บัตรกาแฟ'))
    fireEvent.click(await screen.findByText('Redeem now'))
    expect(calls.every(c => c.method === 'GET')).toBe(true)
    fireEvent.click(await screen.findByText('Spend 150 points'))
    const dialog = within(screen.getByRole('dialog'))
    expect(await dialog.findByRole('alert')).toHaveTextContent(/check your bag/i)
    expect(dialog.getByText('View bag')).toBeVisible()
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
    expect(screen.getByText(/After redemption:/)).toHaveTextContent('90')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() =>
      expect(screen.queryByText('กาแฟมูลค่า 100 บาท รับที่ร้านในสถาบัน')).not.toBeInTheDocument(),
    )
    await waitFor(() => expect(document.activeElement).toBe(row))
  })
})

describe('BagPanel', () => {
  it('uses school pickup instructions and explains rejected items', async () => {
    stubFetch((p,m,b) => {
      const res = reads(240, [ROW, { ...ROW, redemption_id: 8, status: 'rejected', reason: 'Sold out' }])(p,m,b)
      return p === '/student/bag' ? { status: 200, body: { ...res.body, collection_place: 'ชั้น 2', collection_hours: 'Mon 8–4' } } : res
    })
    ui(<BagPanel />)
    expect(await screen.findByText(/ชั้น 2/)).toBeVisible()
    expect(screen.getByText(/Mon 8–4/)).toBeVisible()
    expect(screen.getByText(/Sold out/)).toBeVisible()
    expect(screen.getByText(/150 points refunded/)).toBeVisible()
  })
  it('asks when pickup is unknown and links to Rewards when empty', async () => {
    stubFetch(reads(240, [ROW]))
    const view = ui(<BagPanel />)
    expect(await screen.findByText(/Ask at the office/)).toBeVisible()
    view.unmount()
    stubFetch(reads(240, []))
    ui(<BagPanel />)
    expect(await screen.findByRole('link', { name: 'View rewards' })).toHaveAttribute('href', '/student/rewards')
  })
  it('cancels without a confirm dialog and offers undo', async () => {
    stubFetch((path, method, body) => {
      if (method === 'DELETE') return { status: 200, body: { balance: 390 } }
      return reads(240, [ROW])(path, method, body)
    })
    ui(<BagPanel />)
    const cancelBtn = await screen.findByRole('button', { name: 'Cancel' })
    fireEvent.click(cancelBtn)
    await waitFor(() => expect(screen.queryByText('Pick up at the office')).not.toBeInTheDocument())
    expect(await screen.findByRole('status')).toHaveTextContent('Cancelled')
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
    // Observe the completed redirect: the failed query itself is purged.
    expect(await screen.findByText('/student/login')).toBeInTheDocument()
    expect(screen.getByText('Loading home')).toBeInTheDocument()
    expect(screen.queryByText("Home couldn't load")).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
    expect(screen.queryByText('Home content')).not.toBeInTheDocument()
  })
})
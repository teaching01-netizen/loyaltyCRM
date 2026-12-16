import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { pocketClient } from '../test/mount-pocket'
import { CheckInRoute } from './checkin'

vi.mock('../shared/ui/qr-scanner', () => ({
  QrScanner: ({ open, onScanned }: { open: boolean; onScanned: (value: string) => void }) =>
    open ? <button onClick={() => onScanned('tok2')}>Use fresh code</button> : null,
}))

function LoginDestination() {
  const { pathname, search } = useLocation()
  return <p>{pathname}{search}</p>
}

function renderCheckin(route = '/checkin/tok1') {
  return render(
    <QueryClientProvider client={pocketClient()}>
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/checkin/:token" element={<CheckInRoute />} />
          <Route path="/student/login" element={<LoginDestination />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function handlers(state: { identified: boolean; scanned: boolean }, earned = 10) {
  return (path: string, method: string, _body: unknown) => {
    if (method === 'GET' && path === '/checkin/tok1')
      return {
        status: 200,
        body: {
          valid: true,
          course_name: 'Maths',
          session_name: 'Class 1',
          expires_at: '2026-12-09T10:00:00Z',
          student: null,
        },
      }
    if (method === 'POST' && path === '/checkin/tok1/identify') {
      state.identified = true
      return {
        status: 200,
        body: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: 240 },
      }
    }
    if (method === 'POST' && path === '/checkin/tok1/scan') {
      state.scanned = true
      return {
        status: 200,
        body: {
          checked_in: true,
          already: false,
          student: { wcode: 'W000001', full_name: 'Test' },
          points: { awarded: 10, balance: 250, campaign_name: 'Attendance' },
        },
      }
    }
    if (method === 'GET' && path === '/checkin/tok1/rewards')
      return {
        status: 200,
        body: {
          balance: state.scanned ? 250 : 240,
          rewards: [
            { reward_id: 1, name: 'Coffee', points: 150, ends_on: '2027-01-01', redeemed: false, insufficient_point: false },
            { reward_id: 2, name: 'Movie', points: 300, ends_on: '2027-01-01', redeemed: false, insufficient_point: true },
          ],
        },
      }
    if (method === 'GET' && path === '/checkin/tok1/me') {
      if (!state.identified) return problem(401, 'unauthenticated', 'UNAUTHENTICATED')
      return {
        status: 200,
        body: {
          student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: state.scanned ? 250 : 240 },
          months: [],
          month: '',
          entries: [],
          bag: [],
          you: {
            session_id: 9,
            session_name: 'Class 1',
            course_id: 1,
            course_name: 'Maths',
            scan_reason: '', scan_points: 10,
            checked_in: state.scanned,
            points_earned: state.scanned ? earned : 0,
          },
        },
      }
    }
    return problem(404, 'not stubbed')
  }
}

describe('CheckInRoute scan kind', () => {
  it('identifies, checks in, and shows the arrival with the provider balance and nearest reward', async () => {
    stubFetch(handlers({ identified: false, scanned: false }))
    renderCheckin()

    fireEvent.change(await screen.findByLabelText('Student number'), {
      target: { value: 'W000001' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    const checkIn = await screen.findByRole('button', { name: 'Confirm check-in' })
    expect(screen.getByText(/10 points for this check-in/)).toBeVisible()
    fireEvent.click(checkIn)

    expect(await screen.findByText('+10')).toBeInTheDocument()
    expect(await screen.findByText('50 more points')).toBeInTheDocument()
    await waitFor(() => expect(screen.getAllByText('250').length).toBeGreaterThan(0))
  })

  it('confirms the course and session even when attendance earns no points', async () => {
    stubFetch(handlers({ identified: true, scanned: true }, 0))
    renderCheckin()
    await screen.findByText("You're checked in")
    const status = screen.getByRole('status')
    expect(status).toHaveTextContent("You're checked in")
    expect(status).toHaveTextContent('Maths')
    expect(status).toHaveTextContent('Class 1')
    expect(screen.queryByText('Points earned')).toBeNull()
  })

  it('shows the dead-code screen when the token is refused', async () => {
    stubFetch((path, method, _body) => {
      if (method === 'GET' && path === '/checkin/tok1')
        return problem(410, 'This code has expired', 'QR_EXPIRED')
      return problem(404, 'not stubbed')
    })
    renderCheckin()
    expect(await screen.findByText("This code doesn’t work")).toBeInTheDocument()
  })

  it('offers retry and a way back when the code check fails transiently', async () => {
    let attempts = 0
    stubFetch((path, method, _body) => {
      if (path === '/checkin/tok1/me') return problem(401, 'unauthenticated')
      if (method === 'GET' && path === '/checkin/tok1') {
        attempts += 1
        if (attempts === 1) return problem(500, 'The corridor connection blinked', 'INTERNAL')
        return {
          status: 200,
          body: {
            valid: true,
            course_name: 'Maths',
            session_name: 'Class 1',
            expires_at: '2026-12-09T10:00:00Z',
            student: null,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderCheckin()
    expect(await screen.findByText("Couldn’t check this code")).toBeInTheDocument()
    expect(await screen.findByText('The corridor connection blinked')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to start' })).toHaveAttribute('href', '/')
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByLabelText('Student number')).toBeInTheDocument()
    expect(attempts).toBe(2)
  })
})
describe('First visit and recovery', () => {
  it('accepts six digits, waits for confirmation and clears identity on a shared phone', async () => {
    const state = { identified: false, scanned: false }
    const handler = handlers(state)
    const { calls } = stubFetch((path, method, body) => {
      if (path === '/student/logout') {
        state.identified = false
        return { status: 200, body: {} }
      }
      return handler(path, method, body)
    })
    renderCheckin()
    const input = await screen.findByLabelText('Student number')
    expect(input).toHaveAttribute('inputmode', 'numeric')
    fireEvent.change(input, { target: { value: '000001' } })
    fireEvent.click(screen.getByText('Continue'))
    await screen.findByText('Confirm check-in')
    expect(calls.find(c => c.path.endsWith('/identify'))?.body).toEqual({ wcode: 'W000001' })
    expect(state.scanned).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Rewards view' }))
    expect(await screen.findByText('Coffee')).toBeVisible()
    expect(screen.getByText(/Check-in pending/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Classes view' }))
    expect(await screen.findByText('Confirm check-in')).toBeVisible()
    expect(state.scanned).toBe(false)
    fireEvent.click(screen.getByText('Not you? Change student'))
    expect(await screen.findByLabelText('Student number')).toHaveValue('')
    expect(screen.queryByText('W000001')).toBeNull()
  })

  it('preserves the number across a rescan but never auto-submits it', async () => {
    const state = { identified: false, scanned: false }
    const handler = handlers(state)
    stubFetch((path, method, body) => {
      if (path === '/checkin/tok1/identify') return problem(410, 'Expired', 'QR_EXPIRED')
      return handler(path.replace('tok2', 'tok1'), method, body)
    })
    renderCheckin()
    fireEvent.change(await screen.findByLabelText('Student number'), { target: { value: 'w000001' } })
    fireEvent.click(screen.getByText('Continue'))
    fireEvent.click(await screen.findByText('Scan new QR'))
    fireEvent.click(screen.getByText('Use fresh code'))
    expect(await screen.findByLabelText('Student number')).toHaveValue('000001')
    expect(state.identified).toBe(false)
    expect(state.scanned).toBe(false)
  })

  it('allows browsing but routes a scan-only student to sign in for a redemption or bag', async () => {
    stubFetch(handlers({ identified: true, scanned: true }))
    renderCheckin()
    fireEvent.click(await screen.findByText('Explore rewards'))
    fireEvent.click(await screen.findByText('Coffee'))
    expect(await screen.findByText('Sign in to redeem')).toHaveAttribute('href', '/student/login?next=rewards&reward=1')
    expect(screen.queryByText('Redeem now')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Bag view' }))
    expect(await screen.findByText('Sign in to view bag')).toHaveAttribute('href', '/student/login?next=bag')
  })
})

it('does not confirm against a different tab’s replacement student session', async () => {
  document.cookie = 'student_csrf=first; path=/'
  const { calls } = stubFetch(handlers({ identified: true, scanned: false }))
  renderCheckin()
  const button = await screen.findByRole('button', {name: 'Confirm check-in'})
  document.cookie = 'student_csrf=second; path=/'
  fireEvent.click(button)
  await screen.findByRole('alert')
  expect(calls.some(c => c.path.endsWith('/scan'))).toBe(false)
  document.cookie = 'student_csrf=; Max-Age=0; path=/'
})

it('rejects a QR for another session before the student can confirm', async () => {
  const { calls } = stubFetch(handlers({ identified: true, scanned: false }))
  renderCheckin('/checkin/tok1?session=42')
  expect(await screen.findByText('Different class')).toBeVisible()
  expect(screen.getByText('Scan new QR')).toBeVisible()
  expect(screen.queryByText('Confirm check-in')).toBeNull()
  expect(calls.every(c => c.method === 'GET')).toBe(true)
})

it('recovers a 401 in place without restoring the refused session or losing digits', async () => {
  const handler = handlers({ identified: false, scanned: false })
  stubFetch((p,m,b) => p.endsWith('/scan') ? problem(401, 'expired') : handler(p,m,b))
  renderCheckin()
  fireEvent.change(await screen.findByLabelText('Student number'), { target: { value: '000001' } })
  fireEvent.click(screen.getByText('Continue'))
  fireEvent.click(await screen.findByText('Confirm check-in'))
  fireEvent.click(await screen.findByText('Enter student number again'))
  expect(await screen.findByLabelText('Student number')).toHaveValue('000001')
  expect(screen.queryByText('W000001')).toBeNull()
})

it('blocks an unenrolled restored identity and offers a switch', async () => {
  const handler = handlers({ identified: true, scanned: false })
  stubFetch((p,m,b) => {
    const res = handler(p,m,b)
    if ('you' in res.body && res.body.you) res.body.you.scan_reason = 'NOT_ENROLLED'
    return res
  })
  renderCheckin()
  expect(await screen.findByText(/not enrolled/i)).toBeVisible()
  expect(screen.queryByText('Confirm check-in')).toBeNull()
  expect(screen.getByText('Not you? Change student')).toBeVisible()
  expect(screen.queryByText(/before you confirm/)).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Rewards view' }))
  expect(await screen.findByText('Coffee')).toBeVisible()
  expect(screen.queryByText(/Return to Classes to confirm/)).toBeNull()
  expect(screen.getByText(/Check-in unavailable/)).toBeVisible()
})

it.each([['ACCOUNT_EXPIRED', /account has expired/i], ['STUDENT_TERMINATED', /account is closed/i]] as const)(
  'lets another student check in on a phone with a refused %s session', async (code, message) => {
    const state = { identified: false, scanned: false }
    const handler = handlers(state)
    const { calls } = stubFetch((path, method, body) => {
      if (path.endsWith('/me') && !state.identified) return problem(403, 'refused', code)
      return handler(path, method, body)
    })
    renderCheckin()
    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    fireEvent.click(screen.getByRole('button', { name: 'Use another student number' }))
    const number = await screen.findByLabelText('Student number')
    expect(number).toHaveValue('')
    expect(calls.filter(c => c.path.endsWith('/me'))).toHaveLength(1)
    fireEvent.change(number, { target: { value: '000001' } })
    fireEvent.click(screen.getByText('Continue'))
    expect(await screen.findByText('Confirm check-in')).toBeVisible()
    expect(state.scanned).toBe(false)
  },
)

it('keeps a signed-in student’s receipt and bag after the class closes', async () => {
  const handler = handlers({ identified: true, scanned: true })
  stubFetch((p,m,b) => {
    if (p === '/checkin/tok1') return problem(409, 'closed', 'SESSION_CLOSED')
    const res = handler(p,m,b)
    return p.endsWith('/me') ? { status: 200, body: { ...res.body, signed_in: true } } : res
  })
  renderCheckin()
  expect(await screen.findByText("You're checked in")).toBeVisible()
  expect(screen.getByRole('link', { name: 'Bag' })).toHaveAttribute('href', '/student/bag')
  expect(screen.queryByText('Sign in')).toBeNull()
})

it('explains zero new points without blocking attendance or counting a prior award as new', async () => {
  const handler = handlers({ identified: true, scanned: false })
  stubFetch((p,m,b) => {
    const res = handler(p,m,b)
    if ('you' in res.body && res.body.you) {
      res.body.you.scan_points = 0
      res.body.you.scan_reason = 'ALREADY_AWARDED'
      res.body.you.points_earned = 10
    }
    if (p.endsWith('/scan')) return { status: 200, body: { checked_in: true, already: false, points: null } }
    return res
  })
  renderCheckin()
  expect(await screen.findByText(/0 new points.*Points already awarded/)).toBeVisible()
  fireEvent.click(screen.getByText('Confirm check-in'))
  expect(await screen.findByText(/No new points/)).toBeVisible()
  expect(screen.queryByText('Points earned')).toBeNull()
})

it('keeps the account visible and allows retry after failed sign-out', async () => {
  const state = { identified: true, scanned: false }
  const handler = handlers(state)
  let fail = true
  stubFetch((p,m,b) => {
    if (p === '/student/logout') {
      if (fail) return problem(503, 'down')
      state.identified = false
      return { status: 204, body: undefined }
    }
    return handler(p,m,b)
  })
  renderCheckin()
  fireEvent.click(await screen.findByText('Not you? Change student'))
  expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t sign out')
  expect(screen.getByText('W000001')).toBeVisible()
  fail = false
  fireEvent.click(screen.getByText('Not you? Change student'))
  expect(await screen.findByLabelText('Student number')).toHaveValue('')
})

it.each([[10, '5 more classes'], [9, '50 more points']])('uses the catalogue rate %i for arrival and reward distance', async (rate, copy) => {
  const handler = handlers({ identified: true, scanned: true })
  stubFetch((p,m,b) => {
    const res = handler(p,m,b)
    return p.endsWith('/rewards') ? { status: 200, body: { ...res.body, per_class_points: rate } } : res
  })
  renderCheckin()
  expect(await screen.findByText(copy)).toBeVisible()
  fireEvent.click(screen.getByText('Explore rewards'))
  expect(await screen.findByText(copy)).toBeVisible()
})

it('keeps the selected reward when a scan-only catalogue expires', async () => {
  const handler = handlers({ identified: true, scanned: true })
  stubFetch((p,m,b) => p.endsWith('/rewards') ? problem(401, 'expired') : handler(p,m,b))
  renderCheckin('/checkin/tok1?view=rewards&reward=2')
  expect(await screen.findByText('/student/login?next=rewards&reward=2')).toBeVisible()
})

it('gives a signed-in student a continuous route before and after check-in', async () => {
  const handler = handlers({ identified: true, scanned: false })
  const { calls } = stubFetch((p,m,b) => {
    const res = handler(p,m,b)
    return p.endsWith('/me') ? { status: 200, body: { ...res.body, signed_in: true } } : res
  })
  renderCheckin('/checkin/tok1?session=9')
  const confirm = await screen.findByText('Confirm check-in')
  expect(screen.getByText('W000001')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Bag' })).toHaveAttribute('href', '/student/bag')
  fireEvent.click(confirm)
  expect(await screen.findByText('Checked in')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Explore rewards' })).toHaveAttribute('href', '/student/rewards')
  expect(screen.queryByText('Sign in for rewards')).toBeNull()
  expect(calls.filter(c => c.method === 'POST').map(c => c.path)).toEqual(['/checkin/tok1/scan'])
})

it('reconciles an uncertain submission without sending another scan', async () => {
  const state = { identified: true, scanned: false }
  const handler = handlers(state)
  const { calls } = stubFetch((p,m,b) => {
    if (p.endsWith('/scan')) {
      state.scanned = true
      return problem(503, 'response lost', 'INTERNAL')
    }
    return handler(p,m,b)
  })
  renderCheckin()
  fireEvent.click(await screen.findByText('Confirm check-in'))
  fireEvent.click(await screen.findByText('Check status'))
  expect(await screen.findByText("You're checked in")).toBeVisible()
  expect(calls.filter(c => c.method === 'POST')).toHaveLength(1)
})

it('offers a return instead of a rescan for a closed session', async () => {
  const handler = handlers({ identified: true, scanned: false })
  stubFetch((p,m,b) => p === '/checkin/tok1' ? problem(409, 'closed', 'SESSION_CLOSED') : handler(p,m,b))
  renderCheckin()
  expect(await screen.findByText('Check-in ended')).toBeVisible()
  expect(screen.queryByText('Scan new QR')).toBeNull()
  expect(screen.getByText('Back to start')).toBeVisible()
})

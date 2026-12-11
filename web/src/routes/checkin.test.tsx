import { fireEvent, screen, waitFor } from '@testing-library/react'
import { Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { mountPocket } from '../test/mount-pocket'
import { CheckInRoute } from './checkin'

function renderCheckin() {
  return mountPocket({
    kind: { type: 'scan', token: 'tok1' },
    route: '/checkin/tok1',
    children: (
      <Routes>
        <Route path="/checkin/:token" element={<CheckInRoute />} />
      </Routes>
    ),
  })
}

function handlers(state: { identified: boolean; scanned: boolean }) {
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
            checked_in: state.scanned,
            points_earned: state.scanned ? 10 : 0,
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

    const checkIn = await screen.findByRole('button', { name: 'Check in' })
    fireEvent.click(checkIn)

    expect(await screen.findByText('+10')).toBeInTheDocument()
    expect(await screen.findByText('50 more points')).toBeInTheDocument()
    await waitFor(() => expect(screen.getAllByText('250').length).toBeGreaterThan(0))
  })

  it('shows the dead-code screen when the token is refused', async () => {
    stubFetch((path, method, _body) => {
      if (method === 'GET' && path === '/checkin/tok1')
        return problem(410, 'This code has expired', 'QR_EXPIRED')
      return problem(404, 'not stubbed')
    })
    renderCheckin()
    expect(await screen.findByText("This code doesn't work")).toBeInTheDocument()
  })

  it('offers retry and a way back when the code check fails transiently', async () => {
    let attempts = 0
    stubFetch((path, method, _body) => {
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
    expect(await screen.findByText("This code doesn't work")).toBeInTheDocument()
    expect(await screen.findByText('The corridor connection blinked')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to start' })).toHaveAttribute('href', '/')
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByLabelText('Student number')).toBeInTheDocument()
    expect(attempts).toBe(2)
  })
})
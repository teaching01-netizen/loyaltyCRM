import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { StudentCourseRoute } from './student-course'

function at(daysFromToday: number, hour: number) {
  const d = new Date()
  d.setDate(d.getDate() + daysFromToday)
  d.setHours(hour, 0, 0, 0)
  return d.toISOString()
}

function sess(over: Record<string, unknown>) {
  return {
    session_id: 1,
    seq: 1,
    session_name: '',
    status: 'scheduled',
    points: 20,
    checked_in: false,
    points_earned: 0,
    ...over,
  }
}

function detailBody() {
  return {
    course: {
      course_id: 5,
      course_name: 'ACT English PPP',
      teacher_name: 'Teacher A',
      starts_on: '2026-01-01',
      ends_on: '2026-03-31',
      detail: '',
      image_url: '',
    },
    progress: { attended: 1, held: 3, points_earned: 10, upcoming: 1 },
    sessions: [
      sess({ session_id: 51, seq: 1, session_name: 'ครั้งที่ 1', status: 'closed', starts_at: at(-7, 10), checked_in: true, points_earned: 10 }),
      sess({ session_id: 52, seq: 2, session_name: 'ครั้งที่ 2', status: 'closed', starts_at: at(-6, 10) }),
      sess({ session_id: 53, seq: 3, session_name: 'ครั้งที่ 3', status: 'cancelled', starts_at: at(-5, 10) }),
      sess({ session_id: 54, seq: 4, session_name: 'สัปดาห์นี้', status: 'live', starts_at: at(0, 10) }),
      sess({ session_id: 55, seq: 5, session_name: 'สัปดาห์หน้า', status: 'scheduled', starts_at: at(7, 10) }),
    ],
  }
}

function renderCourse(id = '5') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/student/courses/' + id]}>
        <Routes>
          <Route path="/student/courses/:courseId" element={<StudentCourseRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StudentCourse detail', () => {
  it.each(['not-a-course', '0', '-2', '3.5', '1e3', '9007199254740992'])('rejects malformed id %s without fetching', id => {
    const { calls } = stubFetch(() => problem(500, 'bad path'))
    renderCourse(id)
    expect(screen.getByRole('link', { name: 'Back to classes' })).toHaveAttribute('href', '/student')
    expect(screen.getByText('Invalid course link')).toBeVisible()
    expect(calls).toHaveLength(0)
  })

  it('retries a temporary outage instead of claiming the course is gone', async () => {
    let attempts = 0
    stubFetch(() => ++attempts === 1 ? problem(503, 'down', 'INTERNAL') : { status: 200, body: detailBody() })
    renderCourse()
    fireEvent.click(await screen.findByText('Try again'))
    expect(await screen.findByText('ACT English PPP')).toBeVisible()
  })

  it('renders server progress and the whole term, past most recent first', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/courses/5') return { status: 200, body: detailBody() }
      if (method === 'GET' && path === '/student/me')
        return { status: 200, body: { student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 10 }, classes: [] } }
      return problem(404, 'not stubbed')
    })
    const { container } = renderCourse()
    expect(await screen.findByRole('heading', { name: 'ACT English PPP' })).toBeInTheDocument()
    expect(screen.getByText(/Teacher A/)).toBeInTheDocument()
    expect(screen.getByText('1/3')).toBeInTheDocument()
    expect(screen.getByText('10')).toBeInTheDocument()
    // Past, most recent first: missed (seq 2) before attended (seq 1),
    // cancelled labelled as its own thing.
    const text = container.textContent ?? ''
    expect(screen.getByText(/Check-in ended · No check-in recorded/)).toBeVisible()
    expect(text.indexOf('Check-in ended')).toBeLessThan(text.indexOf('Checked in +10'))
    expect(screen.getByText('Cancelled')).toBeInTheDocument()
    expect(screen.getByText('สัปดาห์หน้า')).toBeInTheDocument()
  })

  it('offers the camera scan on the live card and never posts a direct check-in', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/courses/5') return { status: 200, body: detailBody() }
      if (method === 'GET' && path === '/student/me')
        return { status: 200, body: { student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 10 }, classes: [] } }
      return problem(404, 'not stubbed')
    })
    renderCourse()
    fireEvent.click(await screen.findByRole('button', { name: /Scan to check in/ }))
    // Scan-only: opening the scanner posts nothing; without a camera the
    // student gets the phone-camera fallback instead.
    expect(await screen.findByText(/Can't open the camera/)).toBeInTheDocument()
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('answers a course outside the enrolment with the not-found state', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/courses/5') return problem(404, 'course')
      if (method === 'GET' && path === '/student/me')
        return { status: 200, body: { student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 10 }, classes: [] } }
      return problem(404, 'not stubbed')
    })
    renderCourse()
    expect(await screen.findByText('Course not found')).toBeInTheDocument()
  })
})
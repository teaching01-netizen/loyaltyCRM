import { fireEvent, render, screen, waitFor } from '@testing-library/react'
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
    can_check_in: false,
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
      sess({ session_id: 54, seq: 4, session_name: 'สัปดาห์นี้', status: 'live', starts_at: at(0, 10), can_check_in: true }),
      sess({ session_id: 55, seq: 5, session_name: 'สัปดาห์หน้า', status: 'scheduled', starts_at: at(7, 10) }),
    ],
  }
}

function renderCourse() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/student/courses/5']}>
        <Routes>
          <Route path="/student/courses/:courseId" element={<StudentCourseRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StudentCourse detail', () => {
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
    expect(text.indexOf('ไม่ได้เข้าเรียน')).toBeLessThan(text.indexOf('เช็คอินแล้ว +10'))
    expect(screen.getByText('ยกเลิก')).toBeInTheDocument()
    expect(screen.getByText('สัปดาห์หน้า')).toBeInTheDocument()
  })

  it('checks in from the live card and refetches the detail', async () => {
    let detailGets = 0
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/courses/5') {
        detailGets++
        return { status: 200, body: detailBody() }
      }
      if (method === 'GET' && path === '/student/me')
        return { status: 200, body: { student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 10 }, classes: [] } }
      if (method === 'POST' && path === '/student/classes/54/checkin')
        return { status: 200, body: { already: false, student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 30 }, points: { awarded: 20, balance: 30, campaign_name: 'English' }, checked_in: true } }
      return problem(404, 'not stubbed')
    })
    renderCourse()
    fireEvent.click(await screen.findByRole('button', { name: /เช็คอิน/ }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
    await waitFor(() => expect(detailGets).toBeGreaterThanOrEqual(2))
  })

  it('answers a course outside the enrolment with the not-found state', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/courses/5') return problem(404, 'course')
      if (method === 'GET' && path === '/student/me')
        return { status: 200, body: { student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 10 }, classes: [] } }
      return problem(404, 'not stubbed')
    })
    renderCourse()
    expect(await screen.findByText('ไม่พบคอร์สนี้')).toBeInTheDocument()
  })
})
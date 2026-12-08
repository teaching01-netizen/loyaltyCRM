import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { StudentHomeRoute } from './student-home'

function homeBody(checkedIn: boolean) {
  return {
    student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 240 },
    classes: [
      { session_id: 3, session_name: 'สัปดาห์นี้', course_id: 1, course_name: 'English A1', status: 'live', points: 10, checked_in: checkedIn, points_earned: checkedIn ? 10 : 0, can_check_in: true },
    ],
  }
}

function renderHome() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/student']}>
        <StudentHomeRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StudentHome check-in', () => {
  it('flips optimistically and rolls back on failure', async () => {
    let release!: (v: { status: number; body: unknown }) => void
    const gate = new Promise<{ status: number; body: unknown }>((res) => {
      release = res
    })
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: homeBody(false) }
      if (method === 'POST') return gate
      return problem(404, 'not stubbed')
    })
    renderHome()
    const btn = await screen.findByRole('button', { name: /เช็คอิน/ })
    fireEvent.click(btn)
    // Optimistic: the checked state (attendance only, points not yet
    // claimed) shows while the request is in flight.
    expect(await screen.findByText('เช็คอินแล้ว')).toBeInTheDocument()
    expect(screen.getByText('กำลังบันทึก…')).toBeInTheDocument()
    // Refused: flipped back, server sentence (in our Thai) inline.
    release(problem(422, 'closed', 'SESSION_CLOSED'))
    expect(await screen.findByText('คลาสนี้ปิดแล้ว')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /เช็คอิน/ })).toBeInTheDocument(),
    )
  })

  it('keeps the checked state on success', async () => {
    let checked = false
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: homeBody(checked) }
      if (method === 'POST') {
        checked = true
        return { status: 200, body: { points_earned: 10, balance: 250 } }
      }
      return problem(404, 'not stubbed')
    })
    renderHome()
    const btn = await screen.findByRole('button', { name: /เช็คอิน/ })
    fireEvent.click(btn)
    expect(await screen.findByText('เช็คอินแล้ว')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('กำลังบันทึก…')).not.toBeInTheDocument())
  })
})

function at(daysFromToday: number, hour: number) {
  const d = new Date()
  d.setDate(d.getDate() + daysFromToday)
  d.setHours(hour, 0, 0, 0)
  return d.toISOString()
}

function cls(over: Record<string, unknown>) {
  return {
    session_id: 1,
    session_name: '',
    course_id: 1,
    course_name: 'Science',
    status: 'scheduled',
    points: 10,
    checked_in: false,
    points_earned: 0,
    can_check_in: false,
    ...over,
  }
}

function multiBody(classes: unknown[]) {
  return {
    student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 240 },
    classes,
  }
}

// 3 courses: Science live today (10 pts) + 5 future, English scheduled later
// today (20 pts, different value), Maths done earlier today + a null-time
// future session. Dates are built from the local clock so "today" is today
// in whatever timezone the test runs.
function multiClasses() {
  return [
    cls({ session_id: 101, session_name: 'สัปดาห์นี้', course_id: 1, course_name: 'Science', status: 'live', starts_at: at(0, 10), can_check_in: true }),
    cls({ session_id: 109, session_name: 'เช้านี้', course_id: 3, course_name: 'Maths', starts_at: at(0, 8), checked_in: true, points_earned: 10 }),
    cls({ session_id: 102, session_name: 'บ่ายนี้', course_id: 2, course_name: 'English', starts_at: at(0, 13), points: 20 }),
    cls({ session_id: 103, session_name: 'พรุ่งนี้', course_id: 1, course_name: 'Science', starts_at: at(1, 10) }),
    cls({ session_id: 104, session_name: 'สัปดาห์หน้า 1', course_id: 1, course_name: 'Science', starts_at: at(7, 10) }),
    cls({ session_id: 105, session_name: 'สัปดาห์หน้า 2', course_id: 1, course_name: 'Science', starts_at: at(8, 10) }),
    cls({ session_id: 106, session_name: 'สัปดาห์หน้า 3', course_id: 1, course_name: 'Science', starts_at: at(9, 10) }),
    cls({ session_id: 107, session_name: 'สัปดาห์หน้า 4', course_id: 1, course_name: 'Science', starts_at: at(10, 10) }),
    cls({ session_id: 108, session_name: 'นัดพิเศษ', course_id: 3, course_name: 'Maths' }),
  ]
}

describe('StudentHome multi-course', () => {
  it('layers Today (live, done, waiting) above by-course groups without duplicating a session', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: multiBody(multiClasses()) }
      return problem(404, 'not stubbed')
    })
    renderHome()
    expect(await screen.findByRole('heading', { name: 'วันนี้' })).toBeInTheDocument()
    // Live Science card is check-in-able; English (today, 20 pts) waits its turn.
    expect(screen.getByRole('button', { name: /เช็คอิน/ })).toBeInTheDocument()
    expect(screen.getByText('ยังไม่เปิด')).toBeInTheDocument()
    // Done-today Maths stays visible as done.
    expect(screen.getByText('เช็คอินแล้ว')).toBeInTheDocument()
    // English has no future sessions, so it renders once (Today only) — no
    // duplicate group below (R4).
    expect(screen.getAllByText('English')).toHaveLength(1)
    // Science group: next 3 future sessions shown, the rest behind the expander.
    expect(screen.getByText('พรุ่งนี้')).toBeInTheDocument()
    expect(screen.queryByText('สัปดาห์หน้า 3')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /ดูทั้งหมดในคอร์สนี้/ }))
    expect(await screen.findByText('สัปดาห์หน้า 3')).toBeInTheDocument()
    expect(screen.getByText('สัปดาห์หน้า 4')).toBeInTheDocument()
    // Null-time future session renders in its course group.
    expect(screen.getByText('นัดพิเศษ')).toBeInTheDocument()
    // Each course group links onward to its detail page (Phase 2).
    expect(screen.getByRole('link', { name: /ดูรายละเอียด Science/ })).toHaveAttribute(
      'href',
      '/student/courses/1',
    )
  })

  it('shows Thai weekday and date on upcoming rows', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: multiBody(multiClasses()) }
      return problem(404, 'not stubbed')
    })
    renderHome()
    await screen.findByText('พรุ่งนี้')
    const tomorrow = new Date()
    tomorrow.setDate(tomorrow.getDate() + 1)
    const weekday = new Intl.DateTimeFormat('th-TH', { weekday: 'short', day: 'numeric', month: 'short' }).format(tomorrow)
    expect(screen.getByText(new RegExp(weekday))).toBeInTheDocument()
  })

  it('stacks two live classes, each check-in-able', async () => {
    const body = multiBody([
      cls({ session_id: 201, session_name: 'ห้องเอ', course_id: 1, course_name: 'Science', status: 'live', starts_at: at(0, 10), can_check_in: true }),
      cls({ session_id: 202, session_name: 'ห้องบี', course_id: 2, course_name: 'English', status: 'live', starts_at: at(0, 10), points: 20, can_check_in: true }),
    ])
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body }
      return problem(404, 'not stubbed')
    })
    renderHome()
    expect(await screen.findAllByRole('button', { name: /^เช็คอิน$/ })).toHaveLength(2)
  })

  it('distinguishes no classes today from no classes at all', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me')
        return { status: 200, body: multiBody([cls({ session_id: 301, session_name: 'พรุ่งนี้', starts_at: at(1, 10) })]) }
      return problem(404, 'not stubbed')
    })
    renderHome()
    expect(await screen.findByText('วันนี้ไม่มีคลาส')).toBeInTheDocument()
    expect(screen.queryByText('วันนี้ยังไม่มีคลาส')).not.toBeInTheDocument()
    expect(screen.getByText('พรุ่งนี้')).toBeInTheDocument()
  })

  it('keeps the enrolled-in-nothing empty state', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: multiBody([]) }
      return problem(404, 'not stubbed')
    })
    renderHome()
    expect(await screen.findByText('วันนี้ยังไม่มีคลาส')).toBeInTheDocument()
    expect(screen.queryByText('วันนี้ไม่มีคลาส')).not.toBeInTheDocument()
  })
})

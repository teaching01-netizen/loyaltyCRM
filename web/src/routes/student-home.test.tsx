import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { mountPocket } from '../test/mount-pocket'
import { StudentHomeRoute } from './student-home'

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
    ...over,
  }
}

function summary(over: Record<string, unknown> & { course_id: number; course_name: string }) {
  return {
    teacher_name: '',
    starts_on: '2026-10-01',
    ends_on: '2026-12-31',
    attended: 0,
    held: 0,
    upcoming: 0,
    points_earned: 0,
    attendance: [] as { seq: number; state: string }[],
    next: null,
    ...over,
  }
}

function nextOf(row: Record<string, unknown>) {
  return {
    session_id: row.session_id,
    seq: 1,
    session_name: row.session_name,
    starts_at: row.starts_at,
    points: row.points,
    status: row.status,
    checked_in: row.checked_in,
  }
}

function homeBody(checkedIn: boolean) {
  const live = {
    session_id: 3,
    session_name: 'สัปดาห์นี้',
    course_id: 1,
    course_name: 'English A1',
    status: 'live',
    points: 10,
    checked_in: checkedIn,
    points_earned: checkedIn ? 10 : 0,
  }
  return {
    student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 240 },
    classes: [live],
    courses: [
      summary({
        course_id: 1,
        course_name: 'English A1',
        attended: checkedIn ? 1 : 0,
        held: 1,
        points_earned: checkedIn ? 10 : 0,
        attendance: [{ seq: 1, state: checkedIn ? 'attended' : 'live' }],
        next: nextOf(live),
      }),
    ],
  }
}

function multiClasses() {
  return [
    cls({ session_id: 101, session_name: 'เช้านี้', course_id: 1, course_name: 'Science', status: 'live', starts_at: at(0, 10) }),
    cls({ session_id: 109, session_name: 'เช้านี้', course_id: 3, course_name: 'Maths', starts_at: at(0, 8), checked_in: true, points_earned: 10 }),
    cls({ session_id: 102, session_name: 'บ่ายนี้', course_id: 2, course_name: 'English', starts_at: at(0, 13), points: 20 }),
    cls({ session_id: 201, session_name: 'นัดพิเศษ', course_id: 3, course_name: 'Maths' }),
  ]
}

function multiCourses() {
  const byId = new Map(multiClasses().map((r) => [r.session_id, r]))
  const n = (id: number) => nextOf(byId.get(id) as Record<string, unknown>)
  return [
    summary({
      course_id: 1, course_name: 'Science', held: 1, upcoming: 2,
      attendance: [
        { seq: 1, state: 'live' },
        { seq: 2, state: 'upcoming' },
        { seq: 3, state: 'upcoming' },
      ],
      next: n(101),
    }),
    summary({
      course_id: 2, course_name: 'English', upcoming: 1,
      attendance: [{ seq: 1, state: 'upcoming' }],
      next: n(102),
    }),
    summary({
      course_id: 3, course_name: 'Maths', attended: 1, held: 1, upcoming: 1, points_earned: 10,
      attendance: [
        { seq: 1, state: 'attended' },
        { seq: 2, state: 'upcoming' },
      ],
      next: n(201),
    }),
  ]
}

function multiBody(classes: unknown[], courses?: unknown[]) {
  return {
    student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance: 240 },
    classes,
    courses: courses ?? [],
  }
}

function renderHome() {
  return mountPocket({
    kind: { type: 'login' },
    route: '/student',
    children: <StudentHomeRoute />,
  })
}

describe('StudentHome next-up ring', () => {
  it('marks the live class as the one teal-ringed next cell, with no in-list Scan', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: homeBody(false) }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    const liveCell = container.querySelector('[data-attendance-dot="live"]')
    expect(liveCell).not.toBeNull()
    expect(liveCell).toHaveClass('border-tealdeep')
    expect(liveCell).toHaveTextContent('1')
    // Scanning lives in the frame top bar (not mounted in this harness)
    // and on the course page — never as a second state on Home.
    expect(screen.queryByRole('button', { name: /Scan to check in/ })).toBeNull()
  })

  it('shows a plain sequence label when nothing is live', async () => {
    const tomorrow = cls({ session_id: 301, session_name: 'พรุ่งนี้', starts_at: at(1, 10) })
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me')
        return {
          status: 200,
          body: multiBody([tomorrow], [
            summary({ course_id: 1, course_name: 'Science', upcoming: 1, attendance: [{ seq: 1, state: 'upcoming' }], next: nextOf(tomorrow) }),
          ]),
        }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    expect(container.textContent).toContain('Class 1 of 1')
    expect(screen.queryByRole('button', { name: /Scan to check in/ })).toBeNull()
  })

  it('labels a checked-in finished sequence Finished, with no Scan', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: homeBody(true) }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    expect(container.textContent).toContain('Finished')
    expect(screen.queryByRole('button', { name: /Scan to check in/ })).toBeNull()
  })
})
describe('StudentHome one-list layout', () => {
  it('lists every course alphabetically with sequence labels', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: multiBody(multiClasses(), multiCourses()) }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    expect(screen.queryByText('Not open yet')).not.toBeInTheDocument()
    expect(container.textContent).toContain('Class 1 of 3')
    expect(container.textContent).toContain('Class 2 of 2')
    const links = screen.getAllByRole('link', { name: /View details for/ })
    const labels = links.map((l) => l.getAttribute('aria-label'))
    expect(labels).toEqual(['View details for English', 'View details for Maths', 'View details for Science'])
    expect(screen.getByRole('link', { name: /View details for English/ })).toHaveAttribute('href', '/student/courses/2')
  })

  it('marks each live course\'s current cell with the one teal ring and no in-list Scan', async () => {
    const rows = [
      cls({ session_id: 201, session_name: 'ห้องเอ', course_id: 1, course_name: 'Science', status: 'live', starts_at: at(0, 10) }),
      cls({ session_id: 202, session_name: 'ห้องบี', course_id: 2, course_name: 'English', status: 'live', starts_at: at(0, 10), points: 20 }),
    ]
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me')
        return {
          status: 200,
          body: multiBody(rows, [
            summary({ course_id: 1, course_name: 'Science', held: 1, attendance: [{ seq: 1, state: 'live' }], next: nextOf(rows[0]!) }),
            summary({ course_id: 2, course_name: 'English', held: 1, attendance: [{ seq: 1, state: 'live' }], next: nextOf(rows[1]!) }),
          ]),
        }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    expect(screen.queryByRole('button', { name: /Scan to check in/ })).toBeNull()
    expect(container.querySelectorAll('[data-attendance-dot="live"]').length).toBe(2)
    for (const cell of container.querySelectorAll('[data-attendance-dot="live"]')) {
      expect(cell).toHaveClass('border-tealdeep')
    }
  })

  it('renders numbered attendance cells a student can read without a legend', async () => {
    const row = cls({ session_id: 401, session_name: 'เช้านี้', starts_at: at(0, 10), status: 'live' })
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me')
        return {
          status: 200,
          body: multiBody([row], [
            summary({
              course_id: 1, course_name: 'Science', attended: 1, held: 4, upcoming: 1, points_earned: 10,
              attendance: [
                { seq: 1, state: 'attended' },
                { seq: 2, state: 'missed' },
                { seq: 3, state: 'live' },
                { seq: 4, state: 'upcoming' },
                { seq: 5, state: 'missed' },
              ],
              next: nextOf(row),
            }),
          ]),
        }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    const dots = container.querySelectorAll('[data-attendance-dot]')
    expect(dots).toHaveLength(5)
    // Missed cells say so with a universal ✕, attended are filled, and
    // the teal live cell's number matches the "Class 3 of 5" label.
    expect([...dots].filter((d) => d.textContent === '✕')).toHaveLength(2)
    expect(dots[0]).toHaveClass('bg-ink')
    expect(dots[2]).toHaveTextContent('3')
    expect(dots[2]).toHaveClass('border-tealdeep')
    expect(dots[3]).not.toHaveClass('border-tealdeep')
    expect(container.textContent).toContain('Class 3 of 5')
  })

  it('never invents a time label from a stored start', async () => {
    const timed = cls({ session_id: 501, session_name: 'บ่ายนี้', starts_at: at(0, 13) })
    const undated = cls({ session_id: 502, session_name: 'นัดพิเศษ', course_id: 2, course_name: 'English' })
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me')
        return {
          status: 200,
          body: multiBody([timed, undated], [
            summary({ course_id: 1, course_name: 'Science', upcoming: 1, attendance: [{ seq: 1, state: 'upcoming' }], next: nextOf(timed) }),
            summary({ course_id: 2, course_name: 'English', upcoming: 1, attendance: [{ seq: 1, state: 'upcoming' }], next: nextOf(undated) }),
          ]),
        }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Your classes' })
    expect(container.textContent).toContain('Class 1 of 1')
    expect(container.textContent).not.toContain('Today 13:00')
  })

  it('labels finished courses in words', async () => {
    const attendance = Array.from({ length: 21 }, (_, i) => ({ seq: i + 1, state: 'attended' }))
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me')
        return {
          status: 200,
          body: multiBody([], [summary({ course_id: 1, course_name: 'Science', attended: 21, held: 21, attendance })]),
        }
      return problem(404, 'not stubbed')
    })
    const { container } = renderHome()
    expect(await screen.findByRole('progressbar', { name: 'Attended in Science' })).toBeInTheDocument()
    expect(container.querySelectorAll('[data-attendance-dot]')).toHaveLength(0)
    expect(container.textContent).toContain('Finished')
  })

  it('keeps the enrolled-in-nothing empty state', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') return { status: 200, body: multiBody([]) }
      return problem(404, 'not stubbed')
    })
    renderHome()
    expect(await screen.findByText('No classes yet')).toBeInTheDocument()
  })
})

describe('StudentHome points card', () => {
  function stubCatalogue(balance: number, perClass: number, rewards: unknown[]) {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/student/me') {
        const body = homeBody(false)
        return { status: 200, body: { ...body, student: { ...body.student, balance } } }
      }
      if (method === 'GET' && path === '/student/rewards')
        return { status: 200, body: { balance, per_class_points: perClass, rewards } }
      if (method === 'GET' && path === '/student/bag')
        return {
          status: 200,
          body: {
            student: { student_id: 's1', wcode: 'W000001', full_name: 'ทดสอบ', balance },
            months: [], month: '', entries: [], bag: [],
          },
        }
      return problem(404, 'not stubbed')
    })
  }

  it('shows distance to the nearest reward with a progress bar', async () => {
    stubCatalogue(240, 10, [
      { reward_id: 9, name: 'Movie ticket', points: 280, redeemed: false, insufficient_point: true },
    ])
    renderHome()
    const card = await screen.findByRole('link', { name: /240 points\. 4 classes to Movie ticket\. View rewards\./ })
    expect(card).toHaveAttribute('href', '/student/rewards')
    expect(screen.getByRole('progressbar', { name: 'Movie ticket' })).toBeInTheDocument()
    expect(card.textContent).toContain('4 classes to Movie ticket')
  })

  it('announces redeemable rewards instead of distance', async () => {
    stubCatalogue(240, 10, [
      { reward_id: 1, name: 'Coffee voucher', points: 150, redeemed: false, insufficient_point: false },
      { reward_id: 2, name: 'Stationery set', points: 200, redeemed: false, insufficient_point: false },
      { reward_id: 9, name: 'Movie ticket', points: 280, redeemed: false, insufficient_point: true },
    ])
    renderHome()
    const card = await screen.findByRole('link', { name: /2 rewards you can redeem/ })
    expect(card.textContent).toContain('2 rewards you can redeem')
    // No points-distance bar on the card (course progress bars have their own names).
    expect(screen.queryByRole('progressbar', { name: 'Movie ticket' })).toBeNull()
  })

  it('tells a zero-balance student what the first class earns', async () => {
    stubCatalogue(0, 10, [
      { reward_id: 1, name: 'Coffee voucher', points: 150, redeemed: false, insufficient_point: true },
    ])
    renderHome()
    const card = await screen.findByRole('link', { name: /0 points\. First class earns 10 points\. View rewards\./ })
    expect(card.textContent).toContain('First class earns 10 points')
  })
})
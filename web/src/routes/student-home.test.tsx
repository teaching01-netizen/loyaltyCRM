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
import { meQuery } from '../shared/api/ops/session'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { CourseClassesRoute } from './course-classes'

const session = (over: Record<string, unknown>) => ({
  course_id: 5,
  enrolled: 4,
  checked_in: 0,
  campaign: { campaign_id: 9, name: 'Class Attendance 4', kind: 'attendance', points: 10, is_active: true },
  ...over,
})

function detailBody(sessions: unknown[]) {
  return {
    course_id: 5,
    name: 'IELTS PPP R&L (TUE) C4/2026',
    detail: '',
    image_url: '',
    cycle_start: '2026-11-23',
    cycle_end: '2027-01-25',
    cycle_state: 'in_cycle',
    teacher: 'Pi Biebie',
    enrolled: 4,
    sessions,
  }
}

function renderClasses() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(meQuery.queryKey, {permissions: ['class_attendance']})
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/courses/5']}>
        <Routes>
          <Route path="/courses/:courseId" element={<CourseClassesRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('Course class list', () => {
  it('lists every session first; rooms open from a row or the next-class shortcut', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/courses/5') {
        return {
          status: 200,
          body: detailBody([
            session({ session_id: 41, seq: 1, name: 'Class Attendance 1', status: 'closed', checked_in: 4, starts_at: '2026-11-18T10:28:51Z' }),
            session({ session_id: 44, seq: 4, name: 'Class Attendance 4', status: 'scheduled' }),
            session({ session_id: 45, seq: 5, name: 'Class Attendance 5', status: 'scheduled' }),
          ]),
        }
      }
      return problem(404, 'not stubbed')
    })
    renderClasses()

    expect(await screen.findByRole('heading', { name: 'IELTS PPP R&L (TUE) C4/2026' })).toBeInTheDocument()
    expect(screen.getByText('Class attendance')).toBeInTheDocument()
    expect(screen.getByText('3 classes')).toBeInTheDocument()

    // Next-class shortcut points at the first scheduled session (seq 4).
    const shortcut = screen.getByRole('link', { name: /Open room/ })
    expect(shortcut).toHaveAttribute('href', '/rooms/44')
    expect(screen.getByText('Next class')).toBeInTheDocument()

    // Every session is listed and opens its own room.
    expect(screen.getByRole('link', { name: /Class Attendance 1/ })).toHaveAttribute('href', '/rooms/41')
    expect(screen.getByRole('link', { name: /Class Attendance 5/ })).toHaveAttribute('href', '/rooms/45')
  })

  it('says so plainly when the course has no classes yet', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/courses/5') {
        return { status: 200, body: detailBody([]) }
      }
      return problem(404, 'not stubbed')
    })
    renderClasses()

    expect(await screen.findByText('No classes scheduled yet for this course.')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Open room/ })).not.toBeInTheDocument()
  })
})
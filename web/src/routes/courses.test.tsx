import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { CoursesRoute } from './courses'

function renderCourses() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/courses']}>
        <CoursesRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('Courses rows', () => {
  it('makes the whole row a link to the course class list, never straight to a room', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/courses') {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 1,
                name: 'ACT Science PPP (Oct - Dec 2026)',
                cycle_start: '2026-11-24',
                cycle_end: '2027-01-05',
                cycle_state: 'in_cycle',
                enrolled: 6,
                is_active: true,
                teacher: 'Pi Johm',
                live_session_id: 42,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderCourses()

    const row = await screen.findByRole('link', { name: /ACT Science PPP/ })
    expect(row).toHaveAttribute('href', '/courses/1')
    expect(row).toHaveTextContent('View classes')
    expect(row).toHaveTextContent('Live')
  })

  it('still opens the class list for a course with no session yet', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/courses') {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 2,
                name: 'Future Course',
                cycle_start: '2027-02-01',
                cycle_end: '2027-03-01',
                cycle_state: 'upcoming',
                enrolled: 0,
                is_active: true,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderCourses()

    const row = await screen.findByRole('link', { name: /Future Course/ })
    expect(row).toHaveAttribute('href', '/courses/2')
    expect(screen.getByText('View classes')).toBeInTheDocument()
  })
})

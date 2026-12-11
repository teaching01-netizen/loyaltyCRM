import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AdminCoursesRoute } from './admin-courses'

function renderAdminCourses() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/admin/courses']}>
        <AdminCoursesRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AdminCourses rows', () => {
  it('stretches the course-name link across the row to the enrol page', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 7,
                name: 'ACT Science PPP (Oct - Dec 2026)',
                cycle_start: '2026-11-24',
                cycle_end: '2027-01-05',
                cycle_state: 'in_cycle',
                enrolled: 6,
                is_active: true,
                teacher: 'Pi Johm',
                next_session_id: 42,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()

    const name = await screen.findByRole('link', { name: /ACT Science PPP/ })
    expect(name).toHaveAttribute('href', '/admin/courses/7/enrol')
    // The stretched pseudo-element is what makes the whole row tappable;
    // without it the link only covers the name text itself.
    expect(name.className).toContain('after:absolute')
    expect(name.className).toContain('after:inset-0')
    // Row actions stay separate and clickable above the stretched link.
    expect(screen.getByRole('link', { name: 'Open room' })).toHaveAttribute('href', '/rooms/42')
    expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Archive' })).toBeInTheDocument()
  })
})

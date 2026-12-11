import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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
    expect(screen.getByRole('button', { name: /Archive/ })).toBeInTheDocument()
  })

  it('opens Edit in a dialog with the clicked course values, then the next course without stale campaign preselect', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/courses/7/campaigns') {
        return {
          status: 200,
          body: { attendance_campaign_id: 11, enrollment_campaign_id: 21, other_campaign_ids: [31] },
        }
      }
      if (method === 'GET' && path === '/courses/8/campaigns') {
        return {
          status: 200,
          body: { attendance_campaign_id: 12, enrollment_campaign_id: null, other_campaign_ids: [] },
        }
      }
      if (method === 'GET' && path.startsWith('/courses')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 7,
                name: 'ACT Science PPP (Oct - Dec 2026)',
                detail: 'Alpha detail',
                cycle_start: '2026-11-24',
                cycle_end: '2027-01-05',
                cycle_state: 'in_cycle',
                enrolled: 6,
                is_active: true,
                teacher: 'Pi Johm',
                teacher_id: 't1',
              },
              {
                course_id: 8,
                name: 'Beta Course',
                detail: 'Beta detail',
                cycle_start: '2026-12-01',
                cycle_end: '2027-01-10',
                cycle_state: 'in_cycle',
                enrolled: 2,
                is_active: true,
                teacher: 'Pi Johm',
                teacher_id: 't1',
              },
            ],
            total: 2,
            truncated: false,
          },
        }
      }
      if (method === 'GET' && path.startsWith('/campaigns')) {
        return {
          status: 200,
          body: {
            campaigns: [
              { campaign_id: 11, name: 'Attendance Alpha', kind: 'attendance', points: 10 },
              { campaign_id: 12, name: 'Attendance Beta', kind: 'attendance', points: 20 },
              { campaign_id: 21, name: 'Enrol Alpha', kind: 'enrollment', points: 5 },
              { campaign_id: 22, name: 'Enrol Beta', kind: 'enrollment', points: 15 },
              { campaign_id: 31, name: 'Other Alpha', kind: 'normal', points: 7 },
              { campaign_id: 32, name: 'Other Beta', kind: 'specify_course', points: 9 },
            ],
          },
        }
      }
      if (method === 'GET' && path.startsWith('/teachers')) {
        return { status: 200, body: { teachers: [{ user_id: 't1', full_name: 'Pi Johm' }] } }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()

    fireEvent.click((await screen.findAllByRole('button', { name: 'Edit' }))[0] as HTMLElement)
    const dialog = await screen.findByRole('dialog', { name: /Edit course/ })
    expect(within(dialog).getByLabelText('Name')).toHaveValue('ACT Science PPP (Oct - Dec 2026)')
    expect(within(dialog).getByLabelText('Detail')).toHaveValue('Alpha detail')
    await waitFor(() =>
      expect(within(dialog).getByLabelText('Attendance campaign')).toHaveValue('11'),
    )
    expect(within(dialog).getByLabelText('Enrolment campaign')).toHaveValue('21')
    expect(within(dialog).getByLabelText('Teacher')).toHaveValue('t1')
    const otherCheckboxes = within(dialog).getAllByRole('checkbox')
    expect(otherCheckboxes[0]).toBeChecked()
    expect(otherCheckboxes[1]).not.toBeChecked()
    await waitFor(() => expect(within(dialog).getByLabelText('Name')).toHaveFocus())

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1] as HTMLElement)
    const second = await screen.findByRole('dialog', { name: /Edit course/ })
    expect(within(second).getByLabelText('Name')).toHaveValue('Beta Course')
    expect(within(second).getByLabelText('Detail')).toHaveValue('Beta detail')
    // The preselect ref must not survive the switch: Beta shows its own
    // attendance campaign, no enrolment campaign, and no other campaigns.
    await waitFor(() =>
      expect(within(second).getByLabelText('Attendance campaign')).toHaveValue('12'),
    )
    expect(within(second).getByLabelText('Enrolment campaign')).toHaveValue('')
    const secondCheckboxes = within(second).getAllByRole('checkbox')
    expect(secondCheckboxes[0]).not.toBeChecked()
    expect(secondCheckboxes[1]).not.toBeChecked()
    expect(within(second).getByRole('button', { name: /Save course/ })).not.toBeDisabled()
  })
})

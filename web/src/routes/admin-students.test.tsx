import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AdminStudentsRoute } from './admin-students'

function renderStudents() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/admin/students']}>
        <AdminStudentsRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AdminStudents rows', () => {
  it('makes the whole row navigate to the ledger; actions stay separate buttons', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/students')) {
        return {
          status: 200,
          body: {
            students: [
              {
                student_id: 'stu-1',
                full_name: 'Payton Rodboon',
                wcode: 'W240567',
                balance: 120,
                is_active: true,
              },
            ],
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderStudents()

    const rowLink = await screen.findByRole('link', { name: /Payton Rodboon/ })
    expect(rowLink).toHaveAttribute('href', '/students/stu-1')
    // Stretched across the row (the admin-courses pattern), with the
    // row actions above it as bordered buttons.
    expect(rowLink.className).toContain('after:absolute')
    expect(rowLink.className).toContain('after:inset-0')
    expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Terminate' })).toBeInTheDocument()
    // The old bare "Ledger" word-link is gone: the row is the link.
    expect(screen.queryByRole('link', { name: 'Ledger' })).not.toBeInTheDocument()
  })
})

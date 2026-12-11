import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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

  it('opens Edit in a dialog with the clicked student values, then the next student after closing', async () => {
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
                first_name_en: 'Payton',
                last_name_en: 'Rodboon',
                nickname: 'Pay',
                balance: 120,
                is_active: true,
              },
              {
                student_id: 'stu-2',
                full_name: 'Mina Chai',
                wcode: 'W240568',
                first_name_en: 'Mina',
                last_name_en: 'Chai',
                nickname: 'Min',
                balance: 40,
                is_active: true,
              },
            ],
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderStudents()

    fireEvent.click((await screen.findAllByRole('button', { name: 'Edit' }))[0] as HTMLElement)
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('Edit student')
    expect(within(dialog).getByLabelText('W-code')).toHaveValue('W240567')
    expect(within(dialog).getByLabelText('First name')).toHaveValue('Payton')
    expect(within(dialog).getByLabelText('Last name')).toHaveValue('Rodboon')
    expect(within(dialog).getByLabelText('Nickname')).toHaveValue('Pay')
    await waitFor(() => expect(within(dialog).getByLabelText('W-code')).toHaveFocus())

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1] as HTMLElement)
    const second = await screen.findByRole('dialog')
    expect(within(second).getByLabelText('W-code')).toHaveValue('W240568')
    expect(within(second).getByLabelText('First name')).toHaveValue('Mina')
    expect(within(second).getByLabelText('Last name')).toHaveValue('Chai')
    expect(within(second).getByLabelText('Nickname')).toHaveValue('Min')
  })
})

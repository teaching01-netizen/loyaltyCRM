import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem, type StubResponse } from '../test/fetch-stub'
import { AdminStaffRoute } from './admin-staff'

const ROLES = [
  { role_id: 1, name: 'Administrator', permissions: ['administrator'] },
  { role_id: 2, name: 'Teacher', permissions: ['home'] },
]

const STAFF = [
  {
    user_id: 'staff-1',
    email: 'ada@example.com',
    full_name: 'Ada Admin',
    role_id: 1,
    role: 'Administrator',
    permissions: ['administrator'],
    is_active: true,
    created_at: '2026-01-01T00:00:00Z',
  },
  {
    user_id: 'me-1',
    email: 'me@example.com',
    full_name: 'Me Myself',
    role_id: 1,
    role: 'Administrator',
    permissions: ['administrator'],
    is_active: true,
    created_at: '2026-01-01T00:00:00Z',
  },
]

function renderStaff() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/admin/staff']}>
        <AdminStaffRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubStaff(opts: {
  patch?: () => StubResponse | Promise<StubResponse>
} = {}) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path === '/auth/me') {
      return {
        status: 200,
        body: {
          user_id: 'me-1',
          email: 'me@example.com',
          full_name: 'Me Myself',
          role: 'Administrator',
          csrf_token: 'token',
          permissions: ['administrator'],
        },
      }
    }
    if (method === 'GET' && path === '/staff') {
      return { status: 200, body: { staff: STAFF, roles: ROLES } }
    }
    if (method === 'PATCH' && path === '/staff/staff-1') {
      return opts.patch ? opts.patch() : { status: 200, body: {} }
    }
    if (method === 'POST' && path === '/staff') {
      return { status: 200, body: {} }
    }
    return problem(404, 'not stubbed')
  })
}

function patchCalls(calls: { path: string; method: string; body: unknown }[]) {
  return calls.filter((c) => c.method === 'PATCH')
}

describe('Admin staff dialogs and in-row reset', () => {
  it('New account opens a dialog focused on the first field, and create keeps its payload', async () => {
    const { calls } = stubStaff()
    renderStaff()

    fireEvent.click(await screen.findByRole('button', { name: 'New account' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('New account')
    const email = within(dialog).getByLabelText('Email')
    expect(email).toHaveFocus()
    // Source order: Email -> Full Name -> Temporary password -> Role.
    const fullName = within(dialog).getByLabelText('Full name')
    const passwordField = within(dialog).getByLabelText('Temporary password')
    const roleField = within(dialog).getByLabelText('Role')
    expect(email.compareDocumentPosition(fullName) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(fullName.compareDocumentPosition(passwordField) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(passwordField.compareDocumentPosition(roleField) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

    expect(roleField).toHaveValue('')
    fireEvent.change(roleField, {target:{value:'2'}})
    fireEvent.change(email, { target: { value: 'new@example.com' } })
    fireEvent.change(fullName, { target: { value: 'New Person' } })
    fireEvent.change(within(dialog).getByLabelText('Temporary password'), { target: { value: 'password123' } })
    fireEvent.click(within(dialog).getByText('Create account').closest('button') as HTMLElement)

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    const posts = calls.filter((c) => c.method === 'POST' && c.path === '/staff')
    expect(posts).toHaveLength(1)
    expect(posts[0]?.body).toEqual({
      email: 'new@example.com',
      full_name: 'New Person',
      password: 'password123',
      role_id: 2,
    })
  })

  it('reset password expands in-row focused, errors inside the expansion, and Cancel closes it', async () => {
    const { calls } = stubStaff({
      patch: () => problem(400, 'Password must be longer.'),
    })
    renderStaff()

    const resets = await screen.findAllByRole('button', { name: 'Reset password' })
    fireEvent.click(resets[0] as HTMLElement)

    const input = await screen.findByLabelText('New password for Ada Admin')
    expect(input).toHaveFocus()
    // The self row's role select stays disabled; Ada's is enabled at rest.
    expect(screen.getByLabelText('Role for Ada Admin')).not.toBeDisabled()

    fireEvent.change(input, { target: { value: 'newpassword1' } })
    fireEvent.click(screen.getByText('Set password').closest('button') as HTMLElement)

    expect(patchCalls(calls)).toHaveLength(0)
    fireEvent.click(await screen.findByText('Replace password'))
    expect(await screen.findByText('Password must be longer.')).toBeInTheDocument()
    // The failure is reported once, inside the expansion — not also at page top.
    expect(screen.getAllByText('Password must be longer.')).toHaveLength(1)
    expect(screen.getByLabelText('New password for Ada Admin')).toBeInTheDocument()
    expect(patchCalls(calls)).toHaveLength(1)
    expect(patchCalls(calls)[0]?.body).toEqual({ password: 'newpassword1' })

    fireEvent.change(screen.getByRole('searchbox'), {target:{value:'not-a-match'}})
    await waitFor(() => expect(screen.queryByText('Me')).toBeNull())
    expect(input).toHaveValue('newpassword1')
    fireEvent.click(resets[0]!)
    fireEvent.click(within(await screen.findByRole('dialog')).getByText('Cancel'))
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByText('Cancel'))
    expect(input).toHaveValue('newpassword1')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    fireEvent.click(await screen.findByText('Discard changes'))
    await waitFor(() => expect(screen.queryByLabelText('New password for Ada Admin')).not.toBeInTheDocument())
  })

  it('role select is disabled while that row has a patch in flight', async () => {
    let release: (() => void) | undefined
    stubStaff({
      patch: () =>
        new Promise<StubResponse>((resolve) => {
          release = () => resolve({ status: 200, body: {} })
        }),
    })
    renderStaff()

    const select = await screen.findByLabelText('Role for Ada Admin')
    fireEvent.change(select, { target: { value: '2' } })

    expect(select).not.toBeDisabled()
    fireEvent.click(await screen.findByText('Change role'))
    await waitFor(() => expect(select).toBeDisabled())
    // The other row is untouched by this row's pending patch (self stays disabled by isSelf).
    expect(screen.getByLabelText('Role for Me Myself')).toBeDisabled()

    release?.()
    await waitFor(() => expect(screen.getByLabelText('Role for Ada Admin')).not.toBeDisabled())
  })
})

it('filters staff by email and restores the list when cleared', async () => {
  stubStaff()
  renderStaff()
  await screen.findByText('Ada Admin')
  const search = screen.getByRole('searchbox', { name: 'Search staff' })
  fireEvent.change(search, { target: { value: 'ME@EXAMPLE' } })
  await waitFor(() => expect(screen.queryByText('Ada Admin')).toBeNull())
  expect(screen.getByText('me@example.com')).toBeInTheDocument()
  fireEvent.change(search, { target: { value: '' } })
  expect(await screen.findByText('Ada Admin')).toBeInTheDocument()
})

import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem, type StubResponse } from '../test/fetch-stub'
import { AdminRolesRoute } from './admin-roles'

const ROLES = {
  roles: [
    { role_id: 1, name: 'Front desk', permissions: ['home'] },
    { role_id: 2, name: 'Teacher', permissions: ['home', 'course'] },
  ],
  all_permissions: ['home', 'course'],
}

function renderRoles() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/admin/roles']}>
        <AdminRolesRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubRoles(opts: { remove?: () => StubResponse | Promise<StubResponse> } = {}) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path === '/roles') {
      return { status: 200, body: ROLES }
    }
    if (method === 'DELETE' && path === '/roles/1') {
      return opts.remove ? opts.remove() : { status: 200, body: {} }
    }
    return problem(404, 'not stubbed')
  })
}

function deleteCalls(calls: { path: string; method: string; body: unknown }[]) {
  return calls.filter((c) => c.method === 'DELETE')
}

async function openDelete() {
  const triggers = await screen.findAllByRole('button', { name: 'Delete' })
  fireEvent.click(triggers[0] as HTMLElement)
  return screen.findByRole('dialog')
}

describe('Admin roles delete confirmation', () => {
  it('Delete opens a ConfirmDialog with the server-supported consequences; Cancel sends nothing', async () => {
    const { calls } = stubRoles()
    renderRoles()

    const dialog = await openDelete()
    expect(dialog).toHaveTextContent('Delete Front desk?')
    expect(dialog).toHaveTextContent('The role is removed.')
    expect(dialog).toHaveTextContent('server refuses the delete')
    expect(dialog).toHaveTextContent('last administrator role')
    expect(deleteCalls(calls)).toHaveLength(0)
    // ConfirmDialog lands focus on Cancel, not the destructive commit.
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(calls)).toHaveLength(0)
    expect(screen.getByText('Front desk')).toBeInTheDocument()
  })

  it('Confirm calls delete exactly once and the role leaves the list', async () => {
    let release: (() => void) | undefined
    const { calls } = stubRoles({
      remove: () =>
        new Promise<StubResponse>((resolve) => {
          release = () => resolve({ status: 200, body: {} })
        }),
    })
    renderRoles()

    const dialog = await openDelete()
    fireEvent.click(within(dialog).getByText('Delete role').closest('button') as HTMLElement)

    await screen.findByText('Working…')
    expect(deleteCalls(calls)).toHaveLength(1)
    expect(deleteCalls(calls)[0]?.path).toBe('/roles/1')
    // Close is gated while busy: Cancel disabled.
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled()

    release?.()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(calls)).toHaveLength(1)
    expect(screen.queryByText('Front desk')).not.toBeInTheDocument()
    expect(screen.getByText('Teacher')).toBeInTheDocument()
  })

  it('a refused delete stays open with the error inside the dialog', async () => {
    const { calls } = stubRoles({
      remove: () => problem(409, 'That role is still assigned to accounts. Reassign them first.'),
    })
    renderRoles()

    const dialog = await openDelete()
    fireEvent.click(within(dialog).getByText('Delete role').closest('button') as HTMLElement)

    expect(await within(dialog).findByText('That role is still assigned to accounts. Reassign them first.')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.getByText('Front desk')).toBeInTheDocument()
    expect(deleteCalls(calls)).toHaveLength(1)

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deleteCalls(calls)).toHaveLength(1)
  })

  it('create dialog focuses the name input; edit dialog focuses the first checkbox', async () => {
    stubRoles()
    renderRoles()

    fireEvent.click(await screen.findByRole('button', { name: 'Create role' }))
    const createDialog = await screen.findByRole('dialog')
    expect(within(createDialog).getByPlaceholderText('Front desk')).toHaveFocus()
    fireEvent.click(within(createDialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    const edits = screen.getAllByRole('button', { name: 'Edit' })
    fireEvent.click(edits[0] as HTMLElement)
    const editDialog = await screen.findByRole('dialog')
    const checkboxes = within(editDialog).getAllByRole('checkbox')
    expect(checkboxes[0]).toHaveFocus()
  })
})

it('reviews permission changes before submitting',async()=>{
 const {calls}=stubRoles()
 renderRoles()
 fireEvent.click((await screen.findAllByRole('button',{name:'Edit'}))[0]!)
 fireEvent.click(screen.getAllByRole('checkbox')[0]!)
 fireEvent.click(screen.getByText('Cancel'))
 const discard = await screen.findByRole('dialog',{name:'Discard unsaved changes?'})
 fireEvent.click(within(discard).getByText('Cancel'))
 fireEvent.click(screen.getByText('Save permissions'))
 expect(await screen.findByText('Apply permissions')).toBeVisible()
 expect(screen.getByText(/Remove: Home/)).toBeVisible()
 expect(calls.some(c=>c.method==='PUT')).toBe(false)
})

import { meQuery } from '../shared/api/ops/session'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AdminStudentsRoute } from './admin-students'

function renderStudents() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(meQuery.queryKey, {permissions: ['point']})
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
  it('shows W-code, school, both phones, status and expired date on each row', async () => {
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
                school: 'Suankularb School',
                phone: '••••••5678',
                parent_phone: '••••••5432',
                balance: 120,
                is_active: true,
                expires_at: '2099-01-01',
              },
              {
                student_id: 'stu-2',
                full_name: 'Mina Chai',
                wcode: 'W240568',
                balance: 40,
                is_active: false,
              },
              {
                student_id: 'stu-3',
                full_name: 'Old Student',
                wcode: 'W240569',
                school: 'Other School',
                phone: '••••••0000',
                parent_phone: '••••••1111',
                balance: 0,
                is_active: true,
                expires_at: '2020-01-01',
              },
            ],
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderStudents()

    await screen.findByRole('link', { name: /Payton Rodboon/ })
    expect(screen.getByText(/Suankularb School/)).toBeInTheDocument()
    expect(screen.getByText(/W240567/)).toBeInTheDocument()
    expect(screen.getByText(/5678/)).toBeInTheDocument()
    expect(screen.getByText(/5432/)).toBeInTheDocument()
    expect(screen.getByText(/Active · Expired date: 1 Jan 2099/)).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Terminate' })).toHaveLength(2)

    // Terminated row: status word, no-expiry marker, blank-field markers.
    expect(screen.getByText(/Terminated · No expiry date/)).toBeInTheDocument()
    expect(screen.getByText(/No school/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Reactivate/ })).toBeInTheDocument()

    // Past expiry on an active student reads Expired with its date.
    expect(screen.getByText(/Expired · Expired date: 1 Jan 2020/)).toBeInTheDocument()
  })

  it('orders the new-student form W-code, First name, Last name, Nickname, Phone, Parent phone, School', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/students')) {
        return { status: 200, body: { students: [] } }
      }
      return problem(404, 'not stubbed')
    })
    renderStudents()

    fireEvent.click(await screen.findByRole('button', { name: 'New student' }))
    const dialog = await screen.findByRole('dialog')
    const labels = Array.from(dialog.querySelectorAll('label')).map((label) => label.textContent)
    const expected = ['W-code', 'First name', 'Last name', 'Nickname', 'Phone', 'Parent phone', 'School']
    expect(labels.filter((label) => expected.includes(label ?? ''))).toEqual(expected)
  })
})

it('pages through all students and keeps a new student draft on cancelled dismissal',async()=>{
  const students=Array.from({length:21},(_,i)=>({student_id:String(i),full_name:'Student '+i,wcode:'W1000'+i,is_active:true}))
  stubFetch(path => {
    const offset = (Number(new URLSearchParams(path.split('?')[1]).get('page')) - 1) * 10
    return {status:200,body:{students: students.slice(offset,offset+10),total:21,permissions:['student']}}
  })
  renderStudents()
  const expand = await screen.findByRole('button',{name:'Page 3'})
  expect(screen.queryByText('Student 20')).toBeNull()
  fireEvent.click(expand)
  expect(await screen.findByText('Student 20')).toBeVisible()
  fireEvent.click(screen.getByText('New student'))
  const field=await screen.findByLabelText('First name')
  fireEvent.change(field,{target:{value:'Ada'}})
  fireEvent.click(screen.getByText('Cancel'))
  const prompt=await screen.findByRole('dialog',{name:'Discard unsaved changes?'})
  fireEvent.click(within(prompt).getByText('Cancel'))
  expect(field).toHaveValue('Ada')
})

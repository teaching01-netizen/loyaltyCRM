import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AdminCampaignsRoute } from './admin-campaigns'

const alpha = {
  campaign_id: 1,
  code: 'C0001',
  name: 'Alpha campaign',
  kind: 'normal',
  points: 10,
  limit_per_student: 3,
  is_active: true,
}
const beta = {
  campaign_id: 2,
  code: 'C0002',
  name: 'Beta campaign',
  kind: 'attendance',
  points: 25,
  is_active: false,
}
const gamma = {
  campaign_id: 3,
  code: 'C0003',
  name: 'Gamma campaign',
  kind: 'normal',
  points: 40,
  limit_per_student: 5,
  is_active: true,
}
const all = [alpha, beta, gamma]

function stubCampaigns(opts: { attendanceGate?: Promise<void> } = {}) {
  return stubFetch(async (path, method) => {
    if (method === 'GET' && path.startsWith('/campaigns')) {
      const kind = new URLSearchParams(path.split('?')[1] ?? '').get('kind') ?? ''
      if (kind === 'attendance' && opts.attendanceGate) {
        await opts.attendanceGate
      }
      const campaigns = kind === '' ? all : all.filter((c) => c.kind === kind)
      return { status: 200, body: { campaigns } }
    }
    if (method === 'GET' && path.startsWith('/students')) {
      return {
        status: 200,
        body: {
          students: [
            { student_id: 'stu-1', full_name: 'Payton Rodboon', wcode: 'W240567', balance: 120, is_active: true },
            { student_id: 'stu-2', full_name: 'Other Student', wcode: 'W111111', balance: 0, is_active: true },
          ],
        },
      }
    }
    return problem(404, 'not stubbed')
  })
}

function renderCampaigns() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/admin/campaigns']}>
        <AdminCampaignsRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AdminCampaigns dialogs', () => {
  it('opens Edit as a dialog for the clicked row, then shows the next row its own values', async () => {
    stubCampaigns()
    renderCampaigns()
    await screen.findByText('Alpha campaign')

    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[0]!)
    const dialog = await screen.findByRole('dialog', { name: /Edit campaign/ })
    const name = within(dialog).getByLabelText('Name')
    expect(name).toHaveValue('Alpha campaign')
    expect(name).toHaveFocus()
    expect(within(dialog).getByLabelText('Code')).toHaveValue('C0001')
    expect(within(dialog).getByLabelText('Points')).toHaveValue(10)
    expect(within(dialog).getByLabelText('Limit per student')).toHaveValue(3)

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]!)
    const second = await screen.findByRole('dialog', { name: /Edit campaign/ })
    expect(within(second).getByLabelText('Name')).toHaveValue('Beta campaign')
    expect(within(second).getByLabelText('Code')).toHaveValue('C0002')
    expect(within(second).getByLabelText('Points')).toHaveValue(25)
    expect(within(second).getByLabelText('Limit per student')).toHaveValue(null)
  })

  it('opens Give points as a dialog titled by the campaign, focuses search, and resets chosen per campaign', async () => {
    stubCampaigns()
    renderCampaigns()
    await screen.findByText('Alpha campaign')

    fireEvent.click(screen.getAllByRole('button', { name: 'Give points' })[0]!)
    const dialog = await screen.findByRole('dialog', { name: /Alpha campaign/ })
    expect(within(dialog).getByText('10 points each')).toBeInTheDocument()
    const search = within(dialog).getByPlaceholderText(/W-code, name or nickname/)
    expect(search).toHaveFocus()

    fireEvent.change(search, { target: { value: 'Pa' } })
    fireEvent.click(await within(dialog).findByRole('button', { name: /Payton Rodboon/ }))
    expect(await within(dialog).findByRole('button', { name: /W240567 remove/ })).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: 'Give points' })[1]!)
    const second = await screen.findByRole('dialog', { name: /Gamma campaign/ })
    expect(within(second).queryByRole('button', { name: /W240567 remove/ })).not.toBeInTheDocument()
    expect(within(second).getByRole('button', { name: /Give 40 points to nobody yet/ })).toBeInTheDocument()
  })

  it('keeps previous rows visible with an Updating cue while the kind filter refetches', async () => {
    let releaseAttendance!: () => void
    const attendanceGate = new Promise<void>((resolve) => {
      releaseAttendance = resolve
    })
    stubCampaigns({ attendanceGate })
    renderCampaigns()
    await screen.findByText('Alpha campaign')

    fireEvent.click(screen.getByRole('button', { name: 'Attendance' }))

    expect(screen.getByText('Alpha campaign')).toBeInTheDocument()
    expect(screen.getByText('Gamma campaign')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Updating…')
    expect(screen.getByText('Alpha campaign').closest('[aria-busy="true"]')).not.toBeNull()

    releaseAttendance()
    await waitFor(() => expect(screen.queryByText('Alpha campaign')).not.toBeInTheDocument())
    expect(screen.getByText('Beta campaign')).toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('shows the campaign code first and status as a pill', async () => {
    stubCampaigns()
    renderCampaigns()
    const alphaName = await screen.findByText('Alpha campaign')

    const alphaCode = screen.getByText('C0001')
    // Code leads the row: it precedes the name in document order and no
    // longer rides in the type subline.
    expect(alphaCode.compareDocumentPosition(alphaName) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getAllByText('C0001')).toHaveLength(1)
    expect(alphaName.nextElementSibling?.textContent).toBe('Normal')
    expect(screen.queryByText(/Normal · C0001/)).not.toBeInTheDocument()

    const activePills = screen.getAllByText('Active')
    expect(activePills).toHaveLength(2)
    for (const pill of activePills) {
      expect(pill.className).toContain('rounded-pill')
      expect(pill.className).toContain('bg-tealsoft')
      expect(pill.className).toContain('text-tealdeep')
    }

    const inactive = screen.getByText('Inactive')
    expect(inactive.className).toContain('rounded-pill')
    expect(inactive.className).toContain('bg-subtle')
    expect(inactive.className).toContain('text-secondary')
    expect(inactive.className).not.toContain('bg-tealsoft')
    expect(screen.queryByText('Off')).not.toBeInTheDocument()
  })
})

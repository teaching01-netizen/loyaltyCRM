import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { formatDateTime } from '../shared/format'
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

function stubCampaigns(opts: { refuse?: boolean; attendanceGate?: Promise<void> } = {}) {
  // Alpha's recipients, newest first. 25 rows so the sheet's page of 20
  // has a second page; entry 1000 is the one named student.
  let alphaRecipients = [
    {
      entry_id: 1000,
      student_id: 'stu-1',
      wcode: 'W240567',
      full_name: 'Payton Rodboon',
      points: 10,
      by: 'Teacher One',
      at: '2026-12-01T03:00:00Z',
    },
    ...Array.from({ length: 24 }, (_, index) => {
      const entryId = 999 - index
      return {
        entry_id: entryId,
        student_id: 'stu-' + entryId,
        wcode: 'W' + entryId,
        full_name: 'Student ' + entryId,
        points: 10,
        by: 'Teacher One',
        at: '2026-12-01T03:00:00Z',
      }
    }),
  ]
  return stubFetch(async (path, method) => {
    const recipientMatch = path.match(/^\/campaigns\/(\d+)\/recipients/)
    if (method === 'GET' && recipientMatch) {
      const params = new URLSearchParams(path.split('?')[1] ?? '')
      const limit = Number(params.get('limit') ?? '20') || 20
      const afterRaw = params.get('after')
      const after = afterRaw ? Number(afterRaw) : null
      const allRows = Number(recipientMatch[1]) === 1 ? alphaRecipients : []
      const rows = (after === null ? allRows : allRows.filter((row) => row.entry_id < after)).slice(0, limit)
      return {
        status: 200,
        body: { recipients: rows, next_cursor: rows.length > 0 ? rows[rows.length - 1]!.entry_id : null },
      }
    }
    if (method === 'POST' && /^\/campaigns\/1\/awards/.test(path)) {
      if (opts.refuse) return {status:200, body:{awarded:[],failed:[{id:'stu-1',code:'LIMIT',detail:'Limit reached.'}]}}
      alphaRecipients = [
        {
          entry_id: 2000,
          student_id: 'stu-1',
          wcode: 'W240567',
          full_name: 'Payton Rodboon',
          points: 10,
          by: 'Teacher One',
          at: '2026-12-02T03:00:00Z',
        },
        ...alphaRecipients,
      ]
      return { status: 200, body: { awarded: ['stu-1'], failed: [] } }
    }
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
            ...Array.from({length:18},(_,i)=>({student_id:'extra-'+i, full_name:'Extra '+i, wcode:'W'+(200000+i)})),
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
    expect(await within(dialog).findByText(/first 20 matches/)).toBeVisible()
    fireEvent.click(await within(dialog).findByRole('button', { name: /Payton Rodboon/ }))
    expect(await within(dialog).findByRole('button', { name: /W240567 remove/ })).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }))
    const prompt = await screen.findByRole('dialog',{name:'Discard unsaved changes?'})
    fireEvent.click(within(prompt).getByText('Cancel'))
    expect(within(dialog).getByRole('button', {name:/W240567 remove/})).toBeVisible()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }))
    fireEvent.click(await screen.findByText('Discard changes'))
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

  it('lists campaign recipients in the Give points sheet and loads more by cursor', async () => {
    stubCampaigns()
    renderCampaigns()
    await screen.findByText('Alpha campaign')

    fireEvent.click(screen.getAllByRole('button', { name: 'Give points' })[0]!)
    const dialog = await screen.findByRole('dialog', { name: /Alpha campaign/ })

    expect(await within(dialog).findByText('Payton Rodboon')).toBeInTheDocument()
    expect(within(dialog).getByText('W240567')).toBeInTheDocument()
    const byLine = within(dialog).getAllByText(/By Teacher One/)[0]!
    expect(byLine).toHaveTextContent(formatDateTime('2026-12-01T03:00:00Z'))
    expect(within(dialog).getAllByText('10 points').length).toBeGreaterThan(0)

    // First page holds 20 of the 25 stubbed rows: the oldest is not there
    // yet, and Load more follows the cursor to it.
    expect(within(dialog).getByText('Student 981')).toBeInTheDocument()
    expect(within(dialog).queryByText('Student 976')).not.toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: /Load more/ }))
    expect(await within(dialog).findByText('Student 976')).toBeInTheDocument()
    expect(await within(dialog).findByText('Student 999')).toBeInTheDocument()
    await waitFor(() => expect(within(dialog).queryByRole('button', { name: /Load more/ })).not.toBeInTheDocument())
  })

  it('shows no recipients yet for a campaign with none', async () => {
    stubCampaigns()
    renderCampaigns()
    await screen.findByText('Alpha campaign')

    fireEvent.click(screen.getAllByRole('button', { name: 'Give points' })[1]!)
    const dialog = await screen.findByRole('dialog', { name: /Gamma campaign/ })

    expect(await within(dialog).findByText('No recipients yet.')).toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: /Load more/ })).not.toBeInTheDocument()
  })

  it('refreshes the recipients list after an award from the sheet', async () => {
    stubCampaigns()
    renderCampaigns()
    await screen.findByText('Alpha campaign')

    fireEvent.click(screen.getAllByRole('button', { name: 'Give points' })[0]!)
    const dialog = await screen.findByRole('dialog', { name: /Alpha campaign/ })
    await within(dialog).findByText('Payton Rodboon')

    const search = within(dialog).getByPlaceholderText(/W-code, name or nickname/)
    fireEvent.change(search, { target: { value: 'Pa' } })
    fireEvent.click(await within(dialog).findByRole('button', { name: /Payton Rodboon/ }))
    fireEvent.click(within(dialog).getByRole('button', { name: /Give 10 points to 1/ }))

    const review = await screen.findByRole('dialog', {name:/Give 10 points from Alpha/})
    expect(review).toHaveTextContent('W240567')
    fireEvent.click(within(review).getByText('Record awards'))
    expect(await within(dialog).findByText('1 awarded, 0 refused')).toBeInTheDocument()
    const newDate = formatDateTime('2026-12-02T03:00:00Z')
    await waitFor(() => {
      const byLines = within(dialog).getAllByText(/By Teacher One/)
      expect(byLines.some((el) => el.textContent?.includes(newDate))).toBe(true)
    })
  })
})

it('keeps refused students selected and names them by W-code', async () => {
  const { calls } = stubCampaigns({refuse:true})
  renderCampaigns()
  fireEvent.click((await screen.findAllByRole('button',{name:'Give points'}))[0]!)
  fireEvent.change(screen.getByLabelText('Find a student'), {target:{value:'Pa'}})
  fireEvent.click(await screen.findByRole('button',{name:/Payton Rodboon/}))
  fireEvent.click(screen.getByRole('button',{name:/Give 10 points to 1/}))
  expect(calls.some(c=>c.method==='POST')).toBe(false)
  fireEvent.click(await screen.findByText('Record awards'))
  expect(await screen.findByText('W240567: Limit reached.')).toBeVisible()
  expect(screen.getByRole('button',{name:/W240567 remove/})).toBeVisible()
  expect(calls.find(c=>c.method==='POST')?.body).toMatchObject({operation_id:expect.any(String)})
})

// Regression: the award sheet called crypto.randomUUID() directly. That API
// is secure-context only, so on a plain-HTTP LAN origin it is undefined and
// the Give points action threw before sending anything. The fallback must
// still produce an operation id and award.
it('awards campaign points when crypto.randomUUID is unavailable', async () => {
  // Insecure contexts keep getRandomValues but lose randomUUID.
  vi.stubGlobal('crypto', {
    getRandomValues: (array: Uint8Array) => {
      array.fill(7)
      return array
    },
  })
  try {
    const { calls } = stubCampaigns()
    renderCampaigns()
    fireEvent.click((await screen.findAllByRole('button', { name: 'Give points' }))[0]!)
    fireEvent.change(screen.getByLabelText('Find a student'), { target: { value: 'Pa' } })
    fireEvent.click(await screen.findByRole('button', { name: /Payton Rodboon/ }))
    fireEvent.click(screen.getByRole('button', { name: /Give 10 points to 1/ }))
    fireEvent.click(await screen.findByText('Record awards'))
    expect(await screen.findByText('1 awarded, 0 refused')).toBeVisible()
    const post = calls.find((c) => c.method === 'POST' && c.path === '/campaigns/1/awards')
    expect(post?.body).toMatchObject({
      operation_id: expect.stringMatching(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/),
      student_ids: ['stu-1'],
    })
  } finally {
    vi.unstubAllGlobals()
  }
})

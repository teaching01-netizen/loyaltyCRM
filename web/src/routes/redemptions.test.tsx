import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AppShell } from '../app/shell'
import { createMemoryRouter, RouterProvider, MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem, type StubResponse } from '../test/fetch-stub'
import { RedemptionsRoute } from './redemptions'
import { formatDateTime } from '../shared/format'

const AWAITING = [
  {
    redemption_id: 1,
    at: '2026-12-01T00:00:00Z',
    student: { student_id: 'stu-1', wcode: 'W000001', full_name: 'Ada Srisai' },
    reward: { reward_id: 1, name: 'Coffee' },
    points: 10,
    status: 'awaiting',
    age_hours: 3,
  },
  {
    redemption_id: 2,
    at: '2026-12-01T01:00:00Z',
    student: { student_id: 'stu-2', wcode: 'W000002', full_name: 'Ben Boon' },
    reward: { reward_id: 2, name: 'Book' },
    points: 20,
    status: 'awaiting',
    age_hours: 5,
  },
]

const DELIVERED = [
  {
    redemption_id: 3,
    at: '2026-12-01T02:00:00Z',
    student: { student_id: 'stu-3', wcode: 'W000003', full_name: 'Cara Chai' },
    reward: { reward_id: 1, name: 'Coffee' },
    points: 10,
    status: 'delivered',
    age_hours: 9,
  },
]

const REJECTED = [
  {
    redemption_id: 4,
    at: '2026-12-01T03:00:00Z',
    student: { student_id: 'stu-4', wcode: 'W000004', full_name: 'Dan Dee' },
    reward: { reward_id: 2, name: 'Book' },
    points: 20,
    status: 'rejected',
    age_hours: 48,
    reason: 'Damaged voucher',
  },
]

const UNKNOWN_OUTCOME =
  'Delivery outcome unknown. Reloading the queue — confirm each row before handing over again.'

const REWARDS_LIST = [
  { reward_id: 1, name: 'Coffee' },
  { reward_id: 2, name: 'Book' },
]

function renderRedemptions() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/rewards/redemptions']}>
        <RedemptionsRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return client
}

function stubQueue(opts: {
  deliver?: () => StubResponse | Promise<StubResponse>
  delivered?: () => StubResponse | Promise<StubResponse>
}) {
  return stubFetch((path, method, body) => {
    if (method === 'GET' && path === '/auth/me') {
      return {
        status: 200,
        body: {
          user_id: 'user-1',
          email: 'staff@example.com',
          full_name: 'Staff User',
          role: 'staff',
          csrf_token: 'token',
          permissions: ['redemption','reward'],
        },
      }
    }
    if (method === 'POST' && path === '/redemptions/deliver') {
      if (opts.deliver) {
        return opts.deliver()
      }
      const ids = (body as { redemption_ids: number[] }).redemption_ids
      return { status: 200, body: { delivered: ids.map(String), failed: [] } }
    }
    if (method === 'GET' && path.startsWith('/rewards?')) {
      return { status: 200, body: { rewards: REWARDS_LIST } }
    }
    if (method === 'GET' && path.startsWith('/redemptions?status=rejected')) {
      return { status: 200, body: { redemptions: REJECTED, next_cursor: null } }
    }
    if (method === 'GET' && path.startsWith('/redemptions?status=delivered')) {
      return opts.delivered ? opts.delivered() : { status: 200, body: { redemptions: DELIVERED, next_cursor: null } }
    }
    if (method === 'GET' && path.startsWith('/redemptions?')) {
      return { status: 200, body: { redemptions: AWAITING, next_cursor: null } }
    }
    return problem(404, 'not stubbed')
  })
}

function deliverCalls(calls: { path: string; method: string; body: unknown }[]) {
  return calls.filter((c) => c.method === 'POST' && c.path === '/redemptions/deliver')
}

async function openDeliverConfirm() {
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Select all loaded redemptions' }))
  // The visible label span: jsdom has no CSS, so the button's computed
  // name also carries Button's hidden pending label here.
  fireEvent.click(screen.getByText('Deliver').closest('button') as HTMLElement)
  return screen.findByRole('dialog')
}

describe('Redemptions bulk deliver confirmation', () => {
  it('identifies the student and reward before a single delivery', async () => {
    const { calls } = stubQueue({})
    renderRedemptions()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select Ada Srisai' }))
    fireEvent.click(screen.getByText('Deliver').closest('button') as HTMLElement)
    expect(await screen.findByRole('dialog')).toHaveTextContent('Ada Srisai (W000001) · Coffee')
    expect(deliverCalls(calls)).toHaveLength(0)
  })

  it('opens the confirmation naming the count and total points, and Cancel sends nothing', async () => {
    const { calls } = stubQueue({})
    renderRedemptions()

    const dialog = await openDeliverConfirm()
    expect(dialog).toHaveTextContent('Deliver 2 redemptions?')
    expect(dialog).toHaveTextContent('totalling 30 points')
    expect(deliverCalls(calls)).toHaveLength(0)

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deliverCalls(calls)).toHaveLength(0)
    // The selection survives cancelling: the bulk bar is still there.
    expect(screen.getByText('Deliver').closest('button')).toBeInTheDocument()
  })

  it('Confirm sends exactly one deliver request, with the bulk button pending meanwhile', async () => {
    let releaseDeliver: (() => void) | undefined
    const { calls } = stubQueue({
      deliver: () =>
        new Promise<StubResponse>((resolve) => {
          releaseDeliver = () =>
            resolve({ status: 200, body: { delivered: ['1', '2'], failed: [] } })
        }),
    })
    renderRedemptions()

    const dialog = await openDeliverConfirm()
    fireEvent.click(within(dialog).getByText('Deliver').closest('button') as HTMLElement)

    const delivering = await screen.findByText('Delivering')
    const bulkDeliver = delivering.closest('button')
    expect(bulkDeliver).toHaveAttribute('aria-busy', 'true')
    expect(bulkDeliver).toBeDisabled()
    expect(within(bulkDeliver as HTMLElement).getByTestId('button-spinner')).toBeInTheDocument()
    // The shared dialog blocks closing while busy.
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled()
    expect(deliverCalls(calls)).toHaveLength(1)
    expect(deliverCalls(calls)[0]?.body).toEqual({
      redemption_ids: [1, 2],
      operation_id: expect.any(String),
    })

    releaseDeliver?.()
    expect(await screen.findByText(/2 delivered/)).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(deliverCalls(calls)).toHaveLength(1)
  })

  it('shows Updating with a dimmed busy list on a filter switch instead of the previous counts', async () => {
    let releaseDelivered: (() => void) | undefined
    stubQueue({
      delivered: () =>
        new Promise<StubResponse>((resolve) => {
          releaseDelivered = () =>
            resolve({ status: 200, body: { redemptions: DELIVERED, next_cursor: null } })
        }),
    })
    renderRedemptions()
    expect(await screen.findByText(/Ada Srisai/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Delivered' }))

    expect(await screen.findByText('Updating…')).toBeInTheDocument()
    expect(screen.queryByText(/2 delivered/)).not.toBeInTheDocument()
    const busyList = document.querySelector('[aria-busy="true"]')
    expect(busyList).not.toBeNull()
    expect(busyList?.className).toContain('opacity-60')
    // The previous rows stay visible, dimmed, until the new ones land.
    expect(screen.getByText(/Ada Srisai/)).toBeInTheDocument()

    releaseDelivered?.()
    expect(await screen.findByText(/Cara Chai/)).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('Updating…')).not.toBeInTheDocument())
    expect(await screen.findByText(/1 delivered/)).toBeInTheDocument()
  })

  it('on a whole-request failure says the outcome is unknown, keeps the selection through the refetch, and replays the same operation id on retry', async () => {
    let attempt = 0
    const { calls } = stubQueue({
      deliver: () =>
        attempt++ === 0
          ? problem(500, 'The delivery service is unavailable.')
          : { status: 200, body: { delivered: ['1', '2'], failed: [] } },
    })
    renderRedemptions()

    const dialog = await openDeliverConfirm()
    fireEvent.click(within(dialog).getByText('Deliver').closest('button') as HTMLElement)

    // The truthful notice, in the still-open dialog's alert — never a claim
    // that nothing changed. (The page status behind the modal is hidden
    // from the accessibility tree until the dialog closes.)
    expect(await screen.findByRole('alert')).toHaveTextContent(UNKNOWN_OUTCOME)
    expect(document.body.textContent).not.toContain('Nothing changed')

    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.getByRole('status')).toHaveTextContent(UNKNOWN_OUTCOME)

    // The settled refetch (the stub queue again) brings the rows back, and
    // the selection is exactly where it was: both rows still selected.
    expect(await screen.findByText(/Ada Srisai/)).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Select Ada Srisai' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Select Ben Boon' })).toBeChecked()

    // Retry the same batch: the operation id is replayed, not regenerated.
    fireEvent.click(screen.getByText('Deliver').closest('button') as HTMLElement)
    const retryDialog = await screen.findByRole('dialog')
    fireEvent.click(within(retryDialog).getByText('Deliver').closest('button') as HTMLElement)

    expect(await screen.findByText(/2 delivered/)).toBeInTheDocument()
    const posts = deliverCalls(calls)
    expect(posts).toHaveLength(2)
    const first = (posts[0]?.body ?? {}) as { operation_id?: string }
    const second = (posts[1]?.body ?? {}) as { operation_id?: string }
    expect(first.operation_id).toBeTruthy()
    expect(second.operation_id).toBe(first.operation_id)
  })

  it('keeps the operation id while a row is UNRESOLVED, so re-delivering the same batch replays it', async () => {
    let attempt = 0
    const { calls } = stubQueue({
      deliver: () =>
        attempt++ === 0
          ? {
              status: 200,
              body: {
                delivered: ['1'],
                failed: [{ id: '2', code: 'UNRESOLVED', detail: 'This delivery could not be confirmed.' }],
              },
            }
          : { status: 200, body: { delivered: ['1', '2'], failed: [] } },
    })
    renderRedemptions()

    const dialog = await openDeliverConfirm()
    fireEvent.click(within(dialog).getByText('Deliver').closest('button') as HTMLElement)

    expect(await screen.findByText(/1 delivered, 1 failed/)).toBeInTheDocument()
    expect(screen.getByText('This delivery could not be confirmed.')).toBeInTheDocument()
    // Only the failed row stays selected, per the partial-result reporting.
    await waitFor(() => {
      expect(screen.getByRole('checkbox', { name: 'Select Ben Boon' })).toBeChecked()
      expect(screen.getByRole('checkbox', { name: 'Select Ada Srisai' })).not.toBeChecked()
    })

    // The stub queue serves both awaiting rows again after the refetch;
    // selecting the same original batch and delivering replays the kept
    // operation id instead of minting a new intentional batch.
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select all loaded redemptions' }))
    expect(screen.getByRole('checkbox', { name: 'Select Ada Srisai' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Select Ben Boon' })).toBeChecked()
    fireEvent.click(screen.getByText('Deliver').closest('button') as HTMLElement)
    const retryDialog = await screen.findByRole('dialog')
    fireEvent.click(within(retryDialog).getByText('Deliver').closest('button') as HTMLElement)

    expect(await screen.findByText(/2 delivered/)).toBeInTheDocument()
    const posts = deliverCalls(calls)
    expect(posts).toHaveLength(2)
    const first = (posts[0]?.body ?? {}) as { operation_id?: string }
    const second = (posts[1]?.body ?? {}) as { operation_id?: string }
    expect(first.operation_id).toBeTruthy()
    expect(second.operation_id).toBe(first.operation_id)
  })
})

describe('Redemptions row details and filters', () => {
  it('shows redemption id, absolute date/time and age, plus the reason on a rejected row', async () => {
    stubQueue({})
    renderRedemptions()

    expect(await screen.findByText(/Ada Srisai/)).toBeInTheDocument()
    expect(document.body.textContent).toContain('#1')
    expect(document.body.textContent).toContain(formatDateTime('2026-12-01T00:00:00Z'))
    expect(document.body.textContent).toContain('3 hours')

    fireEvent.click(screen.getByRole('button', { name: 'Rejected' }))
    expect(await screen.findByText(/Dan Dee/)).toBeInTheDocument()
    expect(document.body.textContent).toContain('#4')
    expect(document.body.textContent).toContain(formatDateTime('2026-12-01T03:00:00Z'))
    expect(document.body.textContent).toContain('2 days')
    expect(screen.getByText('Damaged voucher')).toBeInTheDocument()
  })

  it('sends reward and redeemed-date filters, keeps them across status tabs, and puts them on the export link', async () => {
    const { calls } = stubQueue({})
    renderRedemptions()

    expect(await screen.findByText(/Ada Srisai/)).toBeInTheDocument()
    expect(await screen.findByRole('option', { name: 'Coffee' })).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Reward'), { target: { value: '1' } })
    await waitFor(() => expect(calls.some((c) => c.path.includes('reward_id=1'))).toBe(true))

    fireEvent.change(screen.getByLabelText('From'), { target: { value: '2026-12-01' } })
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-12-05' } })
    await waitFor(() =>
      expect(
        calls.some((c) => c.path.includes('from=2026-12-01') && c.path.includes('to=2026-12-05')),
      ).toBe(true),
    )

    const href = screen.getByRole('link', { name: /Export CSV/ }).getAttribute('href') ?? ''
    expect(href).toContain('status=awaiting')
    expect(href).toContain('reward_id=1')
    expect(href).toContain('from=2026-12-01')
    expect(href).toContain('to=2026-12-05')

    fireEvent.click(screen.getByRole('button', { name: 'Delivered' }))
    expect(await screen.findByText(/Cara Chai/)).toBeInTheDocument()
    await waitFor(() =>
      expect(
        calls.some(
          (c) =>
            c.method === 'GET' &&
            c.path.startsWith('/redemptions?status=delivered') &&
            c.path.includes('reward_id=1') &&
            c.path.includes('from=2026-12-01') &&
            c.path.includes('to=2026-12-05'),
        ),
      ).toBe(true),
    )
  })
})

it('keeps the rejection reason in the dialog when the row fails', async () => {
  stubQueue({})
  renderRedemptions()
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Select Ada Srisai' }))
  fireEvent.click(screen.getByText('Reject'))
  const dialog = within(await screen.findByRole('dialog'))
  expect(dialog.getByText('W000001')).toHaveClass('num')
  expect(dialog.getByText(/Coffee/)).toHaveTextContent('10 points')
  const field = dialog.getByLabelText('Reason')
  fireEvent.change(field, {target: {value:'Duplicate request'}})
  fireEvent.click(dialog.getByText('Reject'))
  expect(await dialog.findByRole('alert')).toHaveTextContent('not stubbed')
  expect(field).toHaveValue('Duplicate request')
})

it('guards filter changes until discard and identifies capped reward choices',async()=>{
 const rewards=Array.from({length:100},(_,i)=>({reward_id:i+1,name:'Reward '+i}))
 stubFetch(path=>({status:200,body:path==='/auth/me'?{permissions:['redemption','reward'],full_name:'Staff',user_id:'1'}:{rewards,redemptions:AWAITING}}))
 const router=createMemoryRouter([{element:<AppShell/>,children:[{path:'/rewards/redemptions',element:<RedemptionsRoute/>}]}],{initialEntries:['/rewards/redemptions']})
 render(<QueryClientProvider client={new QueryClient()}><RouterProvider router={router}/></QueryClientProvider>)
 expect(await screen.findByText(/Reward filter shows/)).toBeVisible()
 const box=await screen.findByRole('checkbox',{name:'Select Ada Srisai'})
 fireEvent.click(box)
 expect(screen.getByLabelText('Search redemptions')).toBeDisabled()
 fireEvent.click(screen.getByRole('button',{name:'Rejected'}))
 fireEvent.click(within(await screen.findByRole('dialog')).getByText('Cancel'))
 expect(box).toBeChecked()
 fireEvent.click(screen.getByRole('button',{name:'Rejected'}))
 fireEvent.click(await screen.findByText('Discard and leave'))
 await waitFor(()=>expect(router.state.location.search).toContain('status=rejected'))
 await waitFor(()=>expect(screen.getByLabelText('Search redemptions')).not.toBeDisabled())
})

it('blocks a batch when a selected recipient disappears during review', async () => {
  const { calls } = stubQueue({})
  const client = renderRedemptions()
  const dialog = await openDeliverConfirm()
  client.setQueriesData({queryKey: ['redemptions']}, () => ({
    pages: [{ redemptions: AWAITING.slice(1) }], pageParams: [undefined],
  }))
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('no longer visible')
  expect(within(dialog).getByText('Deliver').closest('button')).toBeDisabled()
  expect(within(dialog).getByText('Cancel').closest('button')).toBeEnabled()
  expect(deliverCalls(calls)).toHaveLength(0)
})

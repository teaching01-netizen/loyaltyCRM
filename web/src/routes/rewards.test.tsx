import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { RewardsRoute } from './rewards'

const ALPHA = {
  reward_id: 1,
  name: 'Alpha',
  description: 'First reward',
  points: 10,
  image_url: '',
  starts_on: '2026-01-01',
  ends_on: '2026-12-31',
  is_active: true,
  ordering: 2,
  redeemed: 0,
  state: 'live',
}

const BETA = {
  reward_id: 2,
  name: 'Beta',
  description: 'Second reward',
  points: 20,
  image_url: '',
  starts_on: '2026-02-01',
  ends_on: '2026-11-30',
  is_active: true,
  ordering: 9,
  redeemed: 3,
  state: 'live',
}

function renderRewards() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/rewards']}>
        <RewardsRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubRewards() {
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
          permissions: ['reward'],
        },
      }
    }
    if (method === 'GET' && path === '/rewards?q=') {
      return { status: 200, body: { rewards: [ALPHA, BETA] } }
    }
    if (method === 'GET' && path.startsWith('/rewards?q=')) {
      const q = new URLSearchParams(path.split('?')[1]).get('q') ?? ''
      return {
        status: 200,
        body: { rewards: [ALPHA, BETA].filter((r) => r.name.toLowerCase().includes(q.toLowerCase())) },
      }
    }
    if (method === 'POST' && path === '/rewards') {
      return { status: 200, body: { reward_id: 3, ...(body as object) } }
    }
    if (method === 'PUT' && path.startsWith('/rewards/')) {
      return { status: 200, body: { ...(body as object) } }
    }
    return problem(404, 'not stubbed')
  })
}

describe('Rewards dialogs', () => {
  it('opens Edit in a dialog with the clicked reward values and focus on Name', async () => {
    stubRewards()
    renderRewards()

    const row = (await screen.findByText('Beta')).closest('li') as HTMLElement
    fireEvent.click(within(row).getByRole('button', { name: 'Edit' }))

    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('Edit reward')
    expect(within(dialog).getByLabelText('Name')).toHaveValue('Beta')
    expect(within(dialog).getByLabelText('Points')).toHaveValue(20)
    expect(within(dialog).getByLabelText('Display order')).toHaveValue(9)
    await waitFor(() => expect(within(dialog).getByLabelText('Name')).toHaveFocus())
  })

  it('derives the new reward ordering from the unfiltered list while searching', async () => {
    const { calls } = stubRewards()
    renderRewards()
    expect(await screen.findByText('Beta')).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Search rewards'), { target: { value: 'Alpha' } })
    await waitFor(() => expect(screen.queryByText('Beta')).not.toBeInTheDocument(), { timeout: 3000 })

    fireEvent.click(screen.getByRole('button', { name: 'New reward' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('New reward')
    // Unfiltered max ordering is 9 (Beta), so the next is 10 — not 3,
    // which the filtered list (Alpha, ordering 2) alone would mint.
    expect(within(dialog).getByLabelText('Display order')).toHaveValue(10)

    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Gamma' } })
    fireEvent.change(within(dialog).getByLabelText('Points'), { target: { value: '5' } })
    fireEvent.change(within(dialog).getByLabelText('Starts on'), { target: { value: '2026-01-01' } })
    fireEvent.change(within(dialog).getByLabelText('Ends on'), { target: { value: '2026-12-31' } })
    fireEvent.submit(dialog.querySelector('form') as HTMLElement)

    await waitFor(() => {
      const post = calls.find((c) => c.method === 'POST' && c.path === '/rewards')
      expect(post).toBeDefined()
      expect(post?.body).toMatchObject({ name: 'Gamma', ordering: 10 })
    })
  })

  it('shows the description rich-text editor in source field order', async () => {
    stubRewards()
    renderRewards()

    const row = (await screen.findByText('Beta')).closest('li') as HTMLElement
    fireEvent.click(within(row).getByRole('button', { name: 'Edit' }))

    const dialog = await screen.findByRole('dialog')
    const editor = within(dialog).getByRole('textbox', { name: 'Description' })
    expect(editor).toHaveTextContent('Second reward')
    expect(within(dialog).getByRole('button', { name: 'Bold' })).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Video by URL' })).toBeInTheDocument()

    // Source order: Active, Name, Description, Starts, Ends, Image, Points, Display order.
    const inOrder = [
      within(dialog).getByLabelText('Active'),
      within(dialog).getByLabelText('Name'),
      editor,
      within(dialog).getByLabelText('Starts on'),
      within(dialog).getByLabelText('Ends on'),
      within(dialog).getByLabelText('Reward image'),
      within(dialog).getByLabelText('Points'),
      within(dialog).getByLabelText('Display order'),
    ]
    for (let i = 1; i < inOrder.length; i++) {
      const prev = inOrder[i - 1]!
      const cur = inOrder[i]!
      expect(prev.compareDocumentPosition(cur) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    }
  })

  it('saves the edited rich-text HTML as the description', async () => {
    const { calls } = stubRewards()
    renderRewards()

    const row = (await screen.findByText('Beta')).closest('li') as HTMLElement
    fireEvent.click(within(row).getByRole('button', { name: 'Edit' }))

    const dialog = await screen.findByRole('dialog')
    const editor = within(dialog).getByRole('textbox', { name: 'Description' })
    editor.innerHTML = '<p>Edited <strong>now</strong></p>'
    fireEvent.input(editor)
    fireEvent.submit(dialog.querySelector('form') as HTMLElement)

    await waitFor(() => {
      const put = calls.find((c) => c.method === 'PUT' && c.path.startsWith('/rewards/'))
      expect(put).toBeDefined()
      expect(put?.body).toMatchObject({ description: '<p>Edited <strong>now</strong></p>' })
    })
  })
})

it('confirms hiding a reward before saving',async()=>{
 const {calls}=stubRewards()
 renderRewards()
 const row=(await screen.findByText('Alpha')).closest('li')!
 fireEvent.click(within(row).getByText('Edit'))
 fireEvent.click(screen.getByLabelText('Active'))
 fireEvent.click(screen.getByText('Save reward'))
 expect(await screen.findByText('Deactivate reward')).toBeVisible()
 expect(calls.some(c=>c.method==='PUT')).toBe(false)
})

it('shows the filtered total and protects reward edits on Cancel',async()=>{
 const rewards=Array.from({length:100},(_,i)=>({...ALPHA,reward_id:i+1}))
 stubFetch(()=>({status:200,body:{rewards:rewards.slice(0,10),total:100,permissions:['reward']}}))
 renderRewards()
 expect(await screen.findByText('Showing 1–10 of 100')).toBeVisible()
 fireEvent.click(screen.getByText('New reward'))
 const field=await screen.findByLabelText('Name')
 fireEvent.change(field,{target:{value:'Book'}})
 fireEvent.click(screen.getByText('Cancel'))
 const prompt=await screen.findByRole('dialog',{name:'Discard unsaved changes?'})
 fireEvent.click(within(prompt).getByText('Cancel'))
 expect(field).toHaveValue('Book')
})

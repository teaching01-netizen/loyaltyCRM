import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch } from '../test/fetch-stub'
import { AdminAuditRoute } from './admin-audit'

function entry(id: number) {
  return {
    entry_id: id,
    actor_name: 'Coordinator',
    action: 'points.adjust',
    entity: 'student',
    entity_id: 'e' + id,
    at: '2026-12-01T10:00:00Z',
  }
}

function stubAudit(total = 100) {
  return stubFetch((path) => {
    if (path.startsWith('/audit/actions')) {
      return { status: 200, body: { actions: ['points.adjust'] } }
    }
    if (path.startsWith('/audit')) {
      const params = new URLSearchParams(path.split('?')[1] ?? '')
      if (params.get('entity_id')) {
        return { status: 200, body: { entries: [] } }
      }
      const limit = Number(params.get('limit') ?? '50')
      const start = (Number(params.get('page')) - 1) * limit
      const ids = Array.from({ length: total }, (_, i) => total - i)
      return { status: 200, body: { total, entries: ids.slice(start, start + limit).map(entry) } }
    }
    return { status: 404, body: {} }
  })
}

function renderAudit(url = "/admin/audit") {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[url]}>
        <AdminAuditRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function auditCalls(calls: { path: string }[]) {
  return calls.filter((c) => c.path.startsWith('/audit?'))
}

describe('Admin audit pagination', () => {
  it('reaches older entries and resets on rapid filter changes', async () => {
    const {calls} = stubAudit()
    renderAudit()
    expect(await screen.findByText('e100')).toBeVisible()
    expect(screen.queryByText('e90')).toBeNull()
    fireEvent.click(screen.getByText('Next'))
    expect(await screen.findByText('e90')).toBeVisible()
    fireEvent.change(screen.getByRole('searchbox'), {target:{value:'W12'}})
    fireEvent.change(screen.getByLabelText('Action'), {target:{value:'points.adjust'}})
    fireEvent.change(screen.getByRole('searchbox'), {target:{value:'W123'}})
    await waitFor(() => expect(auditCalls(calls).at(-1)?.path).toContain('entity_id=W123'))
    const path = auditCalls(calls).at(-1)?.path
    expect(path).toContain('page=1')
    expect(path).toContain('action=points.adjust')
    expect(path).toContain('limit=10')
    await waitFor(() => expect(screen.queryByText('Next')).toBeNull())
  })

  it('omits navigation for exactly ten rows', async () => {
    stubAudit(10)
    renderAudit()
    expect(await screen.findByText('e1')).toBeVisible()
    expect(screen.queryByText('Next')).toBeNull()
  })

  it('disables Next on an exact last page and returns to the first', async () => {
    stubAudit(20)
    renderAudit()
    fireEvent.click(await screen.findByText('Next'))
    expect(await screen.findByText('e1')).toBeVisible()
    expect(screen.getByText('Next')).toBeDisabled()
    fireEvent.click(screen.getByText('Previous'))
    expect(await screen.findByText('e20')).toBeVisible()
    expect(screen.getByText('Previous')).toBeDisabled()
  })
})

it('shows a W-code instead of the internal student identifier', async () => {
  const id = '353a76ce-028b-4129-bdbc-6d4f025b5158'
  stubFetch(path => ({status:200,body:path.startsWith('/audit/actions') ? {actions:[]} : {entries:[{...entry(1),entity_id:id,wcode:'W123456'}]}}))
  renderAudit()
  expect(await screen.findByText('W123456')).toBeVisible()
  expect(document.body.textContent).not.toContain(id)
})

it('restores an older page from the URL and returns to its previous page', async () => {
  stubAudit(150)
  renderAudit('/admin/audit?auditPages=11')
  expect(await screen.findByText('e50')).toBeVisible()
  fireEvent.click(screen.getByRole('button', {name:'Previous'}))
  expect(await screen.findByText('e60')).toBeVisible()
  expect(screen.queryByText('e150')).toBeNull()
})

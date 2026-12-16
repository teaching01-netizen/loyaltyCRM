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

// S18 stub: a newest-first log of `total` entries (ids total..1) honouring
// the after cursor and the limit the screen asks for, like the real store.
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
      const after = params.get('after')
      let ids = Array.from({ length: total }, (_, i) => total - i)
      if (after !== null) {
        ids = ids.filter((id) => id < Number(after))
      }
      return { status: 200, body: { entries: ids.slice(0, limit).map(entry) } }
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

describe('Admin audit pagination (S18)', () => {
  it('reaches the 51st entry through Older, and resets paging on filter change', async () => {
    const { calls } = stubAudit()
    renderAudit()

    expect(await screen.findByText('e100')).toBeInTheDocument()
    expect(screen.getByText('e51')).toBeInTheDocument()
    // The 51-fetched probe row (e50) is never displayed on the first page.
    expect(screen.queryByText('e50')).toBeNull()
    expect(calls.some((c) => c.path.startsWith('/audit?') && c.path.includes('limit=51'))).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: /Older entries/ }))
    expect(await screen.findByText('e50')).toBeInTheDocument()
    expect(
      calls.some((c) => c.path.startsWith('/audit?') && c.path.includes('after=51')),
    ).toBe(true)

    // Changing the search resets the cursor stack to the first page.
    fireEvent.change(screen.getByPlaceholderText('W-code or record number'), {
      target: { value: 'someone' },
    })
    await waitFor(
      () => expect(screen.queryByRole('button', { name: /Older entries/ })).toBeNull(),
      { timeout: 3000 },
    )
    const last = auditCalls(calls)[auditCalls(calls).length - 1]
    expect(last?.path).not.toContain('after=')
    expect(last?.path).toContain('entity_id=someone')
    expect(last?.path).toContain('limit=51')
  })

  it('offers no Older button when the log is exactly one page of 50', async () => {
    stubAudit(50)
    renderAudit()

    expect(await screen.findByText('e50')).toBeInTheDocument()
    expect(screen.getByText('e1')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Older entries/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /Newer entries/ })).toBeNull()
  })

  it('offers Older exactly once for 100 entries, then no further Older page', async () => {
    stubAudit(100)
    renderAudit()

    expect(await screen.findByText('e100')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Older entries/ }))

    // Second (last) page: the remaining 50, with Newer back but no Older —
    // an exact last page must not click through to an empty one.
    expect(await screen.findByText('e1')).toBeInTheDocument()
    expect(screen.getByText('e50')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: /Older entries/ })).toBeNull(),
    )
    expect(screen.getByRole('button', { name: /Newer entries/ })).toBeInTheDocument()
  })

  it('Newer returns to the first page', async () => {
    const { calls } = stubAudit(100)
    renderAudit()

    expect(await screen.findByText('e100')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Older entries/ }))
    expect(await screen.findByText('e1')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Newer entries/ }))
    expect(await screen.findByText('e100')).toBeInTheDocument()
    expect(screen.getByText('e51')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Older entries/ })).toBeInTheDocument(),
    )
    const last = auditCalls(calls)[auditCalls(calls).length - 1]
    expect(last?.path).not.toContain('after=')
    expect(last?.path).toContain('limit=51')
  })

  it('resets to the first page after two rapid filter changes, once the debounced search settles', async () => {
    const { calls } = stubAudit(100)
    renderAudit()

    expect(await screen.findByText('e100')).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Enrollment' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Older entries/ }))
    expect(await screen.findByText('e50')).toBeInTheDocument()

    // Two rapid changes before the search debounce settles: type twice,
    // then switch the entity filter — all in the same tick.
    const search = screen.getByPlaceholderText('W-code or record number')
    fireEvent.change(search, { target: { value: 'x' } })
    fireEvent.change(search, { target: { value: 'some' } })
    const entitySelect = screen.getAllByRole('combobox')[1] as HTMLElement
    fireEvent.change(entitySelect, { target: { value: 'enrollment' } })

    // The settled request is the final filter state, from the first page.
    await waitFor(
      () =>
        expect(
          auditCalls(calls).some(
            (c) =>
              c.path.includes('entity=enrollment') &&
              c.path.includes('entity_id=some') &&
              c.path.includes('limit=51') &&
              !c.path.includes('after='),
          ),
        ).toBe(true),
      { timeout: 3000 },
    )
    await waitFor(() => expect(screen.queryByText('e50')).toBeNull(), { timeout: 3000 })
    expect(screen.queryByRole('button', { name: /Older entries/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /Newer entries/ })).toBeNull()
    const last = auditCalls(calls)[auditCalls(calls).length - 1]
    expect(last?.path).not.toContain('after=')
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
  renderAudit('/admin/audit?auditPages=101,51')
  expect(await screen.findByText('e50')).toBeVisible()
  fireEvent.click(screen.getByRole('button', {name:/Newer entries/}))
  expect(await screen.findByText('e100')).toBeVisible()
  expect(screen.queryByText('e150')).toBeNull()
})

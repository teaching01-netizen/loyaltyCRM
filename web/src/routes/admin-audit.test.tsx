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

function stubAudit() {
  return stubFetch((path) => {
    if (path.startsWith('/audit/actions')) {
      return { status: 200, body: { actions: ['points.adjust'] } }
    }
    if (path.startsWith('/audit')) {
      const params = new URLSearchParams(path.split('?')[1] ?? '')
      if (params.get('entity_id')) {
        return { status: 200, body: { entries: [] } }
      }
      const after = params.get('after')
      if (after !== null) {
        // The 51st event and beyond.
        return { status: 200, body: { entries: [entry(50)] } }
      }
      const firstPage = Array.from({ length: 50 }, (_, i) => entry(100 - i))
      return { status: 200, body: { entries: firstPage } }
    }
    return { status: 404, body: {} }
  })
}

function renderAudit() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <AdminAuditRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('Admin audit pagination (S18)', () => {
  it('reaches the 51st entry through Older, and resets paging on filter change', async () => {
    const { calls } = stubAudit()
    renderAudit()

    expect(await screen.findByText('e100')).toBeInTheDocument()
    expect(screen.getByText('e51')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Older entries/ }))
    expect(await screen.findByText('e50')).toBeInTheDocument()
    expect(
      calls.some((c) => c.path.startsWith('/audit?') && c.path.includes('after=51')),
    ).toBe(true)

    // Changing the search resets the cursor stack to the first page.
    fireEvent.change(screen.getByPlaceholderText('Student or entity id'), {
      target: { value: 'someone' },
    })
    await waitFor(
      () => expect(screen.queryByRole('button', { name: /Older entries/ })).toBeNull(),
      { timeout: 3000 },
    )
    const auditCalls = calls.filter((c) => c.path.startsWith('/audit?'))
    const last = auditCalls[auditCalls.length - 1]
    expect(last?.path).not.toContain('after=')
    expect(last?.path).toContain('entity_id=someone')
  })
})
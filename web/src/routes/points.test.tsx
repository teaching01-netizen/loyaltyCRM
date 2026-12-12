import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { PointsRoute } from './points'

const JANUARY = {
  entry_id: 1,
  student_id: 'stu-1',
  wcode: 'W240001',
  full_name: 'Payton Rodboon',
  points: 10,
  origin: 'campaign',
  campaign_name: '',
  course_name: '',
  description: 'January award',
  adjusted: false,
  actor_name: '',
  created_at: '2026-01-15T10:00:00Z',
}

const MARCH = {
  ...JANUARY,
  entry_id: 2,
  description: 'March award',
  created_at: '2026-03-15T10:00:00Z',
}

function stubPoints(presets: unknown[] = []) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path.startsWith('/points/balances')) {
      return {
        status: 200,
        body: {
          students: [
            { student_id: 'stu-1', wcode: 'W240001', full_name: 'Payton Rodboon', nickname: 'Pay', balance: 120, is_active: true },
            { student_id: 'stu-2', wcode: 'W240002', full_name: 'Mina Chai', balance: 40, is_active: true },
          ],
        },
      }
    }
    if (method === 'GET' && path.startsWith('/points/movement')) {
      const params = new URLSearchParams(path.split('?')[1] ?? '')
      const inJanuary = params.get('from') === '2026-01-01' && params.get('to') === '2026-01-31'
      return { status: 200, body: { entries: inJanuary ? [JANUARY] : [MARCH, JANUARY] } }
    }
    if (method === 'POST' && /^\/points\/presets\/\d+\/adjustments\/import(\?.*)?$/.test(path)) {
      return {
        status: 200,
        body: { applied: 2, skipped: [{ wcode: 'W999999', reason: 'Unknown student code' }] },
      }
    }
    if (method === 'GET' && path.startsWith('/points/presets')) {
      return { status: 200, body: { presets } }
    }
    if (method === 'GET' && path.startsWith('/campaigns')) {
      return { status: 200, body: { campaigns: [] } }
    }
    if (method === 'GET' && path.startsWith('/courses')) {
      return { status: 200, body: { courses: [] } }
    }
    return problem(404, 'not stubbed')
  })
}

function renderPoints() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/points']}>
        <PointsRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('Points balances', () => {
  it('shows each student nickname, with the dash marker when blank, in balance order', async () => {
    stubPoints()
    renderPoints()

    const payton = await screen.findByRole('link', { name: 'Payton Rodboon' })
    expect(payton).toHaveAttribute('href', '/students/stu-1')
    expect(payton.closest('li')).toHaveTextContent('Pay')

    const mina = await screen.findByRole('link', { name: 'Mina Chai' })
    expect(mina.closest('li')).toHaveTextContent('—')

    // Balance-descending order comes from the server and is not re-sorted here.
    const names = screen.getAllByRole('link').map((a) => a.textContent).filter((n) => n !== 'Export CSV')
    expect(names).toEqual(['Payton Rodboon', 'Mina Chai'])
  })

  it('carries the balances search into the CSV export href', async () => {
    stubPoints()
    renderPoints()

    expect(await screen.findByRole('link', { name: 'Payton Rodboon' })).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Search students'), { target: { value: 'Pay' } })

    // SearchField debounces 200ms before the page hears the query.
    await waitFor(() => {
      const href = screen
        .getAllByRole('link', { name: 'Export CSV' })
        .map((a) => a.getAttribute('href'))
        .find((h) => h?.includes('/points/balances.csv'))
      expect(href).toContain('q=Pay')
    })
  })
})

describe('Points movement date range', () => {
  it('sends from/to to the movement endpoint, narrows the rows, and carries the range into the CSV export', async () => {
    const { calls } = stubPoints()
    renderPoints()

    expect(await screen.findByText('March award')).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('From'), { target: { value: '2026-01-01' } })
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-01-31' } })

    await waitFor(() => expect(screen.queryByText('March award')).not.toBeInTheDocument(), { timeout: 3000 })
    expect(screen.getByText('January award')).toBeInTheDocument()

    const movementCall = calls.find(
      (c) =>
        c.path.startsWith('/points/movement') &&
        c.path.includes('from=2026-01-01') &&
        c.path.includes('to=2026-01-31'),
    )
    expect(movementCall).toBeDefined()

    const exportLink = screen.getAllByRole('link', { name: 'Export CSV' }).find((a) => a.getAttribute('href')?.includes('/points/movement.csv'))
    expect(exportLink).toBeDefined()
    expect(exportLink?.getAttribute('href')).toContain('from=2026-01-01')
    expect(exportLink?.getAttribute('href')).toContain('to=2026-01-31')
  })
})

describe('Points preset bulk import', () => {
  it('uploads a spreadsheet to the preset, offers the template, and shows the applied/skipped summary', async () => {
    const { calls } = stubPoints([
      { preset_id: 7, reason: 'Late attendance', points: -10, is_active: true, created_at: '2026-01-01' },
    ])
    const { container } = renderPoints()

    expect(await screen.findByText('Late attendance')).toBeInTheDocument()

    const template = screen.getByRole('link', { name: 'Template' })
    expect(template.getAttribute('href')).toContain('/points/presets/import-template')

    const input = container.querySelector('input[type="file"]')
    expect(input).not.toBeNull()
    const file = new File(['W240001'], 'students.xlsx', {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    })
    fireEvent.change(input as HTMLInputElement, { target: { files: [file] } })

    expect(await screen.findByText(/Applied 2/)).toBeInTheDocument()
    expect(screen.getByText(/W999999 — Unknown student code/)).toBeInTheDocument()

    const post = calls.find((c) => c.method === 'POST' && c.path.startsWith('/points/presets/7/adjustments/import'))
    expect(post).toBeDefined()
    expect(post?.path).toContain('operation_id=')
    expect(post?.body).toEqual({ file: '[form-data]' })
  })

  it('persists the operation id across a remount after a lost response, and clears it on confirmed success', async () => {
    window.sessionStorage.clear()
    let posts = 0
    const { calls } = stubFetch((path, method) => {
      if (method === 'POST' && path.startsWith('/points/presets/7/adjustments/import')) {
        posts += 1
        if (posts === 1) return problem(503, 'response lost')
        return { status: 200, body: { applied: 1, skipped: [] } }
      }
      if (method === 'GET' && path.startsWith('/points/presets')) {
        return {
          status: 200,
          body: { presets: [{ preset_id: 7, reason: 'Late attendance', points: -10, is_active: true, created_at: '2026-01-01' }] },
        }
      }
      if (method === 'GET' && path.startsWith('/points/balances')) return { status: 200, body: { students: [] } }
      if (method === 'GET' && path.startsWith('/points/movement')) return { status: 200, body: { entries: [] } }
      if (method === 'GET' && path.startsWith('/campaigns')) return { status: 200, body: { campaigns: [] } }
      if (method === 'GET' && path.startsWith('/courses')) return { status: 200, body: { courses: [] } }
      return problem(404, 'not stubbed')
    })
    const operationIds = () =>
      calls
        .filter((c) => c.method === 'POST' && c.path.startsWith('/points/presets/7/adjustments/import'))
        .map((c) => new URLSearchParams(c.path.split('?')[1] ?? '').get('operation_id'))
    const storedKeys = () =>
      Object.keys(window.sessionStorage).filter((k) => k.startsWith('points-preset-import:'))

    const file = new File(['W240001'], 'students.xlsx', {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    })

    const first = renderPoints()
    expect(await screen.findByText('Late attendance')).toBeInTheDocument()
    fireEvent.change(first.container.querySelector('input[type="file"]') as HTMLInputElement, {
      target: { files: [file] },
    })
    expect(await screen.findByText(/response lost/)).toBeInTheDocument()
    const firstId = operationIds()[0]
    expect(firstId).toBeTruthy()
    // Kept on error — in sessionStorage, so it survives the remount below.
    expect(storedKeys().length).toBe(1)
    first.unmount()

    const second = renderPoints()
    expect(await screen.findByText('Late attendance')).toBeInTheDocument()
    fireEvent.change(second.container.querySelector('input[type="file"]') as HTMLInputElement, {
      target: { files: [file] },
    })
    expect(await screen.findByText(/Applied 1/)).toBeInTheDocument()
    expect(operationIds()[1]).toBe(firstId)
    // Cleared on confirmed success.
    expect(storedKeys()).toEqual([])

    // The next intentional import of the same file is a new operation.
    fireEvent.change(second.container.querySelector('input[type="file"]') as HTMLInputElement, {
      target: { files: [file] },
    })
    await waitFor(() => expect(operationIds().length).toBe(3))
    expect(operationIds()[2]).not.toBe(firstId)
    second.unmount()
    window.sessionStorage.clear()
  })
})

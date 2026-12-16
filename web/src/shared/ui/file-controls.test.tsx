import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { problem, stubFetch } from '../../test/fetch-stub'
import { ImportButton } from './file-controls'

afterEach(() => {
  vi.unstubAllGlobals()
  sessionStorage.clear()
})

// Regression: the import operation id came from crypto.randomUUID() with no
// fallback. On a plain-HTTP origin that call throws (secure-context only),
// the catch block blamed sessionStorage, and every import refused to start.
describe('ImportButton on an origin without crypto.randomUUID', () => {
  it('still starts the import with a generated operation id', async () => {
    vi.stubGlobal('crypto', {
      getRandomValues: (array: Uint8Array) => {
        array.fill(9)
        return array
      },
    })
    const { calls } = stubFetch((path, method) => {
      if (method === 'POST' && path === '/imports/students?preview=1') {
        return { status: 200, body: { rows: [['W-code'], ['W000001']], digest: 'abc123' } }
      }
      if (method === 'POST' && path.startsWith('/imports/students?operation_id=')) {
        return { status: 200, body: { total: 1, succeeded: 1, failures: [] } }
      }
      return problem(404, 'not stubbed: ' + path)
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <ImportButton path="/imports/students" label="Import students" />
      </QueryClientProvider>,
    )

    const input = screen.getByLabelText('Import students')
    fireEvent.change(input, { target: { files: [new File(['x'], 'students.xlsx')] } })
    fireEvent.click(await screen.findByRole('button', { name: 'Apply import' }))

    expect(await screen.findByText('Imported 1 of 1 rows')).toBeVisible()
    const start = calls.find(
      (c) => c.method === 'POST' && c.path.startsWith('/imports/students?operation_id='),
    )
    const operationId = new URLSearchParams(start?.path.split('?')[1] ?? '').get('operation_id')
    expect(operationId).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
    expect(screen.queryByText(/Allow session storage/)).toBeNull()
    await waitFor(() => expect(sessionStorage.length).toBe(0))
  })
})

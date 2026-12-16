import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { SnackbarViewport } from '../shared/snackbar'
import { beginStudentSession } from '../shared/api/keys'
import { problem, stubFetch as stubJsonFetch } from '../test/fetch-stub'
import { StudentDevicesRoute } from './student-devices'

const IPHONE_SAFARI =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
const ANDROID_CHROME =
  'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36'

// SEC-002: the student's own device list renders mocked sessions, marks the
// current device, names each device in plain words, and ends another device
// through the API with a confirmation.
function stubFetch(handler: (path: string, method: string) => { status: number; body?: unknown }) {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    const method = (init?.method ?? 'GET').toUpperCase()
    const { status, body } = handler(url, method)
    return {
      ok: status >= 200 && status < 300,
      status,
      json: async () => body ?? {},
      text: async () => (body ? JSON.stringify(body) : ''),
    } as Response
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('StudentDevicesRoute', () => {
  it('lists devices in plain words and ends another one', async () => {
    const calls: string[] = []
    const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString()
    stubFetch((path, method) => {
      calls.push(method + ' ' + path)
      if (method === 'GET' && path.endsWith('/student/devices')) {
        return {
          status: 200,
          body: {
            devices: [
              { session_id: 'hash-current', ip: '203.0.113.1', user_agent: IPHONE_SAFARI, created_at: '2026-12-01T09:00:00Z', last_seen_at: minutesAgo(0), expires_at: '2027-01-12T09:00:00Z', this_session: true },
              { session_id: 'hash-other', ip: '203.0.113.2', user_agent: ANDROID_CHROME, created_at: '2026-11-01T09:00:00Z', last_seen_at: minutesAgo(3), expires_at: '2026-12-31T09:00:00Z', this_session: false },
            ],
          },
        }
      }
      if (method === 'DELETE') return { status: 204 }
      return { status: 404, body: { code: 'NOT_FOUND' } }
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <StudentDevicesRoute />
          <SnackbarViewport />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/Safari on iPhone/)).toBeInTheDocument()
    expect(screen.getByText(/Chrome on Android/)).toBeInTheDocument()
    expect(screen.getByText(/this device/)).toBeInTheDocument()
    expect(screen.getByText(/Last active 3 minutes ago/)).toBeInTheDocument()
    expect(screen.queryByText(/Mozilla\/5\.0/)).not.toBeInTheDocument()
    // jsdom does not load CSS, so the inactive pending label (visibility:hidden
    // in the browser) stays in the computed name here: match the visible word.
    fireEvent.click(screen.getByRole('button', { name: /^End/ }))
    await waitFor(() => expect(calls.some((c) => c === 'DELETE /api/v1/student/devices/hash-other')).toBe(true))
    expect(await screen.findByText('Device signed out.')).toBeInTheDocument()
  })

  // Regression: the list key was the bare ['student-devices'], which the
  // session transition does not clear, so the next student on a shared phone
  // saw the previous student's devices until the refetch settled.
  it('keys the list by session generation so a new student never sees the previous student’s devices', async () => {
    let student: 'A' | 'B' = 'A'
    let releaseB: (() => void) | undefined
    const gate = new Promise<void>((resolve) => {
      releaseB = resolve
    })
    const device = (id: string, userAgent: string, ip: string, thisSession: boolean) => ({
      session_id: id,
      ip,
      user_agent: userAgent,
      created_at: '2026-12-01T09:00:00Z',
      last_seen_at: new Date().toISOString(),
      expires_at: '2027-01-12T09:00:00Z',
      this_session: thisSession,
    })
    stubJsonFetch(async (path, method) => {
      if (method === 'GET' && path === '/student/devices') {
        if (student === 'A') {
          return {
            status: 200,
            body: { devices: [device('a1', IPHONE_SAFARI, '203.0.113.1', false)] },
          }
        }
        await gate
        return {
          status: 200,
          body: { devices: [device('b1', ANDROID_CHROME, '203.0.113.2', true)] },
        }
      }
      return { status: 404, body: {} }
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <StudentDevicesRoute />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/Safari on iPhone/)).toBeInTheDocument()

    student = 'B'
    act(() => {
      beginStudentSession(client)
    })
    // The previous student's row is gone at once; the new generation loads.
    await waitFor(() => expect(screen.queryByText(/Safari on iPhone/)).toBeNull())
    expect(screen.getByText('Loading devices…')).toBeInTheDocument()

    await act(async () => {
      releaseB?.()
      await Promise.resolve()
    })
    expect(await screen.findByText(/Chrome on Android/)).toBeInTheDocument()
    expect(screen.queryByText(/Safari on iPhone/)).toBeNull()
  })

  it('sends a 401 from the device list through the student expiry path', async () => {
    stubJsonFetch((path, method) => {
      if (method === 'GET' && path === '/student/devices') {
        return problem(401, 'unauthenticated', 'UNAUTHENTICATED')
      }
      return { status: 404, body: {} }
    })
    function LoginProbe() {
      const location = useLocation()
      return (
        <p>{`login:${location.pathname}${location.search}:${String(location.state?.studentExpired === true)}`}</p>
      )
    }
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/student/devices']}>
          <Routes>
            <Route path="/student/devices" element={<StudentDevicesRoute />} />
            <Route path="/student/login" element={<LoginProbe />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('login:/student/login:true')).toBeInTheDocument()
  })
})

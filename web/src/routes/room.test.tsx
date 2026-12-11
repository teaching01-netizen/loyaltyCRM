import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { RoomRoute } from './room'

// jsdom has no EventSource, so the room's live stream needs a stub that can
// be driven by hand: open it, error it, and the chip must follow.
type Listener = (event: unknown) => void

class StubEventSource {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
  static instances: StubEventSource[] = []

  readonly CONNECTING = 0
  readonly OPEN = 1
  readonly CLOSED = 2
  readyState = StubEventSource.CONNECTING
  onopen: ((event: Event) => void) | null = null
  onerror: ((event: Event) => void) | null = null
  onmessage: ((event: MessageEvent) => void) | null = null
  private listeners = new Map<string, Listener[]>()

  constructor(readonly url: string) {
    StubEventSource.instances.push(this)
  }

  addEventListener(type: string, listener: Listener) {
    const existing = this.listeners.get(type) ?? []
    existing.push(listener)
    this.listeners.set(type, existing)
  }

  removeEventListener(type: string, listener: Listener) {
    this.listeners.set(
      type,
      (this.listeners.get(type) ?? []).filter((candidate) => candidate !== listener),
    )
  }

  close() {
    this.readyState = StubEventSource.CLOSED
  }

  emitOpen() {
    this.readyState = StubEventSource.OPEN
    const event = new Event('open')
    this.onopen?.(event)
    this.dispatch('open', event)
  }

  emitError() {
    // A reconnecting EventSource reports CONNECTING on error, not CLOSED.
    this.readyState = StubEventSource.CONNECTING
    const event = new Event('error')
    this.onerror?.(event)
    this.dispatch('error', event)
  }

  private dispatch(type: string, event: Event) {
    for (const listener of this.listeners.get(type) ?? []) {
      listener(event)
    }
  }
}

function makeRoom() {
  return {
    session: {
      session_id: 7,
      course_id: 3,
      seq: 1,
      name: 'Class 1',
      status: 'live',
      enrolled: 2,
      checked_in: 1,
      campaign: {
        campaign_id: 1,
        name: 'Attendance',
        kind: 'normal',
        points: 10,
        is_active: true,
      },
      limit_participation_points: 25,
    },
    qr: {
      rotation: 1,
      svg: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="black"/></svg>',
      token: 'token-1',
      issued_at: new Date(Date.now() - 1000).toISOString(),
      expires_at: new Date(Date.now() + 44_000).toISOString(),
      rotations_remaining: 5,
      cycle_exhausted: false,
    },
    roster: [
      {
        student_id: 'stu-1',
        wcode: 'W000001',
        full_name: 'Ada Srisai',
        checked_in: true,
        checkin_source: 'manual',
        points_awarded: 20,
        can_award: true,
      },
      {
        student_id: 'stu-2',
        wcode: 'W000002',
        full_name: 'Ben Boon',
        checked_in: false,
        points_awarded: 0,
        can_award: true,
      },
    ],
  }
}

function stubRoom(body = makeRoom()) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path === '/sessions/7') {
      return { status: 200, body }
    }
    if (method === 'DELETE' && path === '/sessions/7/checkins/stu-1') {
      return { status: 200, body: {} }
    }
    if (method === 'POST' && path === '/sessions/7/awards') {
      return { status: 200, body: {} }
    }
    return problem(404, 'not stubbed')
  })
}

function renderRoom() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/rooms/7']}>
        <Routes>
          <Route path="/rooms/:sessionId" element={<RoomRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

async function streamInstance(): Promise<StubEventSource> {
  return waitFor(() => {
    expect(StubEventSource.instances).toHaveLength(1)
    return StubEventSource.instances[0]!
  })
}

beforeEach(() => {
  StubEventSource.instances = []
  vi.stubGlobal('EventSource', StubEventSource)
})

afterEach(() => {
  vi.unstubAllGlobals()
  StubEventSource.instances = []
})

describe('Room closed roster awards', () => {
  it('offers awards to checked-in students only, with no manual check-in', async () => {
    const closed = makeRoom()
    closed.session.status = 'closed'
    closed.roster[0]!.can_award = true
    closed.roster[1]!.can_award = false
    stubRoom(closed)
    renderRoom()

    expect(await screen.findByText('This class is closed')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Award points to Ada Srisai' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /present manually/ })).not.toBeInTheDocument()
  })
})

describe('Room live chip', () => {
  it('shows Live only while the stream is open, and reconnecting when it errors', async () => {
    stubRoom()
    renderRoom()

    // The roster only renders once the room loads, i.e. in the live branch
    // that carries the chip.
    await screen.findByRole('button', { name: 'Award points to Ada Srisai' })
    const source = await streamInstance()

    // Not opened yet: no Live claim, and the fallback poll is described.
    expect(screen.getByText('Reconnecting · updating every 10s')).toBeInTheDocument()
    expect(screen.queryByText('Live')).not.toBeInTheDocument()

    act(() => {
      source.emitOpen()
    })
    expect(await screen.findByText('Live')).toBeInTheDocument()
    expect(screen.queryByText(/Reconnecting/)).not.toBeInTheDocument()

    act(() => {
      source.emitError()
    })
    expect(await screen.findByText('Reconnecting · updating every 10s')).toBeInTheDocument()
    expect(screen.queryByText('Live')).not.toBeInTheDocument()
  })
})

describe('Room award sheet', () => {
  it('disables submit above the remaining cap (session limit 25, already awarded 20)', async () => {
    stubRoom()
    renderRoom()

    fireEvent.click(await screen.findByRole('button', { name: 'Award points to Ada Srisai' }))
    const dialog = await screen.findByRole('dialog')
    const input = within(dialog).getByLabelText('Points')
    const submit = () =>
      within(dialog).getByText(/Award .* points/).closest('button') as HTMLElement

    // Only 5 more this class, so the sheet opens at 5.
    expect(input).toHaveValue(5)
    expect(submit()).not.toBeDisabled()

    fireEvent.change(input, { target: { value: '6' } })
    expect(submit()).toBeDisabled()

    fireEvent.change(input, { target: { value: '5' } })
    expect(submit()).not.toBeDisabled()

    fireEvent.change(input, { target: { value: '0' } })
    expect(submit()).toBeDisabled()
  })
})

describe('Room undo manual check-in', () => {
  it('asks first, naming the student and the attendance record, and sends nothing until confirmed', async () => {
    const { calls } = stubRoom()
    renderRoom()

    fireEvent.click(
      await screen.findByRole('button', { name: 'Remove manual check-in for Ada Srisai' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('Ada Srisai')
    expect(dialog).toHaveTextContent(/attendance record/)
    expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(0)

    // The shared ConfirmDialog lands focus on Cancel, not the commit.
    const cancel = within(dialog).getByRole('button', { name: 'Cancel' })
    await waitFor(() => expect(cancel).toHaveFocus())

    fireEvent.click(within(dialog).getByText('Remove check-in').closest('button') as HTMLElement)
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    const deletes = calls.filter((c) => c.method === 'DELETE')
    expect(deletes).toHaveLength(1)
    expect(deletes[0]?.path).toBe('/sessions/7/checkins/stu-1')
  })
})

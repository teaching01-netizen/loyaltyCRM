import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { qk } from '../shared/api/keys'
import type { Room } from '../shared/api/types'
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

  emitEvent(type: string, data?: unknown) {
    const event = new MessageEvent(type, {
      data: data === undefined ? '' : JSON.stringify(data),
    })
    this.dispatch(type, event)
  }

  emitCheckin(payload: unknown) {
    this.emitEvent('checkin', payload)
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

function stubServerRoom(getRoomBody: () => ReturnType<typeof makeRoom>) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path === '/sessions/7') {
      return { status: 200, body: structuredClone(getRoomBody()) }
    }
    return problem(404, 'not stubbed')
  })
}

function roomGETs(calls: { method: string; path: string }[]) {
  return calls.filter((c) => c.method === 'GET' && c.path === '/sessions/7').length
}

function cachedRoom(client: QueryClient) {
  return client.getQueryData<Room>(qk.room(7))
}

function renderRoom() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const utils = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/rooms/7']}>
        <Routes>
          <Route path="/rooms/:sessionId" element={<RoomRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { ...utils, client }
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

// Findings 03/14: live roster patching. Wire shapes mirror the Go
// CheckinEvent producers: class award (points only), scan (qr, no points
// fields even when the scan auto-awards), manual (added_by, no full_name),
// undo (removed_by only).
describe('Room stream points-only events (03)', () => {
  it('points for an absent student never flip attendance, headcount or source; totals refresh from server', async () => {
    let server = makeRoom()
    stubServerRoom(() => server)
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ben Boon' })
    const source = await streamInstance()
    expect(cachedRoom(client)?.session.checked_in).toBe(1)

    // Another teacher awards participation points to absent Ben.
    server = structuredClone(server)
    server.roster[1]!.points_awarded = 15
    server.roster[1]!.can_award = false

    act(() => {
      source.emitCheckin({ student_id: 'stu-2', points_awarded: 15, awarded_by: 'Teacher Two' })
    })

    // Authoritative totals/can_award arrive via refetch, not synthesis.
    await waitFor(() => expect(screen.getByText('+15')).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument()

    const room = cachedRoom(client)!
    const ben = room.roster.find((e) => e.student_id === 'stu-2')!
    expect(ben.checked_in).toBe(false)
    expect(ben.checked_in_at).toBeUndefined()
    expect(ben.checkin_source).toBeUndefined()
    expect(ben.points_awarded).toBe(15)
    expect(ben.can_award).toBe(false)
    expect(room.session.checked_in).toBe(1)
    // Still absent in the UI: manual-entry affordance, no Undo.
    expect(screen.getByRole('button', { name: 'Mark Ben Boon present manually' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Remove manual check-in for Ben Boon' })).not.toBeInTheDocument()
  })

  it('duplicate delivery of the same points event does not double-count', async () => {
    let server = makeRoom()
    stubServerRoom(() => server)
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ben Boon' })
    const source = await streamInstance()

    server = structuredClone(server)
    server.roster[1]!.points_awarded = 10

    const payload = { student_id: 'stu-2', points_awarded: 10, awarded_by: 'Teacher Two' }
    act(() => {
      source.emitCheckin(payload)
      source.emitCheckin(payload)
    })

    await waitFor(() => expect(screen.getByText('+10')).toBeInTheDocument())
    await waitFor(() => {
      const room = cachedRoom(client)!
      expect(room.roster.find((e) => e.student_id === 'stu-2')?.points_awarded).toBe(10)
    })
    const room = cachedRoom(client)!
    expect(room.roster.find((e) => e.student_id === 'stu-2')?.checked_in).toBe(false)
    expect(room.session.checked_in).toBe(1)
  })
})

describe('Room stream manual check-in (14a)', () => {
  it('uses added_by for the staff name, and undo removes attendance', async () => {
    const server = makeRoom()
    stubServerRoom(() => server)
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ben Boon' })
    const source = await streamInstance()
    const at = new Date().toISOString()

    act(() => {
      source.emitCheckin({
        student_id: 'stu-2',
        source: 'manual',
        checked_in_at: at,
        added_by: 'Teacher Two',
        note: 'Phone battery dead',
      })
    })

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Remove manual check-in for Ben Boon' })).toBeInTheDocument(),
    )
    let room = cachedRoom(client)!
    let ben = room.roster.find((e) => e.student_id === 'stu-2')!
    expect(ben.checked_in).toBe(true)
    expect(ben.checkin_source).toBe('manual')
    expect(ben.checked_in_at).toBe(at)
    expect(ben.added_by).toBe('Teacher Two')
    expect(room.session.checked_in).toBe(2)

    act(() => {
      source.emitCheckin({ student_id: 'stu-2', removed_by: 'Teacher Two' })
    })

    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Remove manual check-in for Ben Boon' })).not.toBeInTheDocument(),
    )
    room = cachedRoom(client)!
    ben = room.roster.find((e) => e.student_id === 'stu-2')!
    expect(ben.checked_in).toBe(false)
    expect(ben.checkin_source).toBeUndefined()
    expect(ben.added_by).toBeUndefined()
    expect(room.session.checked_in).toBe(1)
    expect(screen.getByRole('button', { name: 'Mark Ben Boon present manually' })).toBeInTheDocument()
  })
})

describe('Room stream QR auto-award (14b)', () => {
  it('scan attendance lands, then authoritative points/can_award refresh from server', async () => {
    let server = makeRoom()
    stubServerRoom(() => server)
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ben Boon' })
    const source = await streamInstance()

    // The scan auto-awarded 10 (attendance campaign, limit 1) server-side;
    // the wire event itself carries no points fields.
    server = structuredClone(server)
    server.session.checked_in = 2
    server.roster[1]!.checked_in = true
    server.roster[1]!.checkin_source = 'qr'
    server.roster[1]!.points_awarded = 10
    server.roster[1]!.can_award = false

    act(() => {
      source.emitCheckin({
        student_id: 'stu-2',
        wcode: 'W000002',
        full_name: 'Ben Boon',
        checked_in_at: new Date().toISOString(),
        source: 'qr',
      })
    })

    await waitFor(() => expect(screen.getByText('+10')).toBeInTheDocument())
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument(),
    )
    const room = cachedRoom(client)!
    const ben = room.roster.find((e) => e.student_id === 'stu-2')!
    expect(ben.checked_in).toBe(true)
    expect(ben.checkin_source).toBe('qr')
    expect(ben.points_awarded).toBe(10)
    expect(ben.can_award).toBe(false)
    expect(room.session.checked_in).toBe(2)
  })

  it('coalesces bursts during a fetch into exactly one trailing refresh', async () => {
    let server = makeRoom()
    let release: (() => void) | null = null
    let gateNext = false
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path === '/sessions/7') {
        if (gateNext) {
          gateNext = false
          return new Promise<{ status: number; body: unknown }>((resolve) => {
            release = () => resolve({ status: 200, body: structuredClone(server) })
          })
        }
        return { status: 200, body: structuredClone(server) }
      }
      return problem(404, 'not stubbed')
    })
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ada Srisai' })
    const source = await streamInstance()
    const initialGETs = roomGETs(calls)

    server = structuredClone(server)
    server.roster[1]!.points_awarded = 15
    server.roster[1]!.can_award = false
    gateNext = true

    act(() => {
      source.emitCheckin({ student_id: 'stu-2', points_awarded: 15, awarded_by: 'Teacher Two' })
    })
    await waitFor(() => expect(roomGETs(calls)).toBe(initialGETs + 1))

    // More events land while that fetch is in flight; server moves again.
    server = structuredClone(server)
    server.roster[0]!.points_awarded = 25
    server.roster[0]!.can_award = false
    act(() => {
      source.emitCheckin({ student_id: 'stu-1', points_awarded: 5, awarded_by: 'Teacher Two' })
      source.emitCheckin({ student_id: 'stu-2', points_awarded: 15, awarded_by: 'Teacher Two' })
      source.emitCheckin({ student_id: 'stu-2', points_awarded: 15, awarded_by: 'Teacher Two' })
    })
    release!()

    await waitFor(() => expect(screen.getByText('+15')).toBeInTheDocument())
    await waitFor(() => expect(screen.getByText('+25')).toBeInTheDocument())
    // Initial + gated fetch + exactly one trailing refresh.
    await waitFor(() => expect(roomGETs(calls)).toBe(initialGETs + 2))
    const room = cachedRoom(client)!
    expect(room.roster.find((e) => e.student_id === 'stu-1')).toMatchObject({
      points_awarded: 25,
      can_award: false,
      checked_in: true,
    })
    expect(room.roster.find((e) => e.student_id === 'stu-2')).toMatchObject({
      points_awarded: 15,
      can_award: false,
      checked_in: false,
    })
    expect(room.session.checked_in).toBe(1)
  })
})

describe('Room stream resync and second window (14)', () => {
  it('resync after reconnect adopts authoritative server state', async () => {
    let server = makeRoom()
    stubServerRoom(() => server)
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ben Boon' })
    const source = await streamInstance()

    act(() => {
      source.emitError()
    })
    server = structuredClone(server)
    server.session.checked_in = 2
    server.roster[1]!.checked_in = true
    server.roster[1]!.checkin_source = 'manual'
    ;(server.roster[1] as { added_by?: string }).added_by = 'Teacher Two'

    act(() => {
      source.emitOpen()
      source.emitEvent('resync')
    })

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Remove manual check-in for Ben Boon' })).toBeInTheDocument(),
    )
    const room = cachedRoom(client)!
    expect(room.session.checked_in).toBe(2)
    expect(room.roster.find((e) => e.student_id === 'stu-2')).toMatchObject({
      checked_in: true,
      added_by: 'Teacher Two',
    })
  })

  it('two windows agree with each other and with a fresh reload after a points event', async () => {
    let server = makeRoom()
    stubServerRoom(() => server)
    const first = renderRoom()

    await within(first.container).findByRole('button', { name: 'Award points to Ben Boon' })
    const firstSource = StubEventSource.instances[0]!

    server = structuredClone(server)
    server.roster[1]!.points_awarded = 15
    server.roster[1]!.can_award = false

    act(() => {
      firstSource.emitCheckin({ student_id: 'stu-2', points_awarded: 15, awarded_by: 'Teacher Two' })
    })
    await within(first.container).findByText('+15')

    // A fresh window loads the same server state from scratch.
    const second = renderRoom()
    await within(second.container).findByText('+15')

    const firstRoom = cachedRoom(first.client)!
    const secondRoom = cachedRoom(second.client)!
    expect(firstRoom.roster).toEqual(secondRoom.roster)
    expect(firstRoom.session.checked_in).toBe(secondRoom.session.checked_in)
    expect(firstRoom.session.checked_in).toBe(1)
    for (const win of [first, second]) {
      expect(within(win.container).queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument()
      expect(within(win.container).getByRole('button', { name: 'Mark Ben Boon present manually' })).toBeInTheDocument()
    }
  })

  // S08: the first open may skip the refetch (the room query just
  // mounted), but every reconnect -- even one landing inside the old
  // 3s throttle window -- must always refetch authoritative state, so
  // a server restart whose fresh ids merely look continuous (published
  // exactly lastID events) still converges.
  it('first open skips refetch, but every rapid reconnect always refetches', async () => {
    let server = makeRoom()
    const { calls } = stubServerRoom(() => server)
    const { client } = renderRoom()

    await screen.findByRole('button', { name: 'Award points to Ben Boon' })
    const source = await streamInstance()
    const initialGETs = roomGETs(calls)

    act(() => {
      source.emitOpen()
    })
    expect(await screen.findByText('Live')).toBeInTheDocument()
    // Flush any fetch a first-open refetch would have fired.
    await act(async () => {})
    expect(roomGETs(calls)).toBe(initialGETs)

    // The server moves while the stream is down, then the stream
    // reconnects immediately -- milliseconds later, deep inside where
    // a 3s throttle would have suppressed the refetch.
    act(() => {
      source.emitError()
    })
    server = structuredClone(server)
    server.session.checked_in = 2
    server.roster[1]!.checked_in = true
    server.roster[1]!.checkin_source = 'qr'

    act(() => {
      source.emitOpen()
    })
    await waitFor(() => expect(cachedRoom(client)?.session.checked_in).toBe(2))
    expect(roomGETs(calls)).toBeGreaterThan(initialGETs)
    expect(cachedRoom(client)?.roster.find((e) => e.student_id === 'stu-2')?.checked_in).toBe(true)

    // A further reconnect right away refetches again: no throttle.
    const getsAfterReconnect = roomGETs(calls)
    act(() => {
      source.emitError()
    })
    act(() => {
      source.emitOpen()
    })
    await waitFor(() => expect(roomGETs(calls)).toBeGreaterThan(getsAfterReconnect))
  })
});

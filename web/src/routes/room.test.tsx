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

it('combines missing attendance with W-code search and resets the roster', async () => {
  stubRoom()
  renderRoom()
  const search = await screen.findByRole('searchbox', { name: 'Search roster' })
  fireEvent.click(screen.getByRole('button', { name: 'Missing only' }))
  expect(screen.queryByText('Ada Srisai')).toBeNull()
  expect(screen.getByText('Ben Boon')).toBeInTheDocument()
  fireEvent.change(search, { target: { value: 'w000001' } })
  expect(await screen.findByText('No matching students')).toBeInTheDocument()
  fireEvent.click(screen.getByText('Reset roster'))
  expect(screen.getByText('Ada Srisai')).toBeInTheDocument()
})

function stubRoom(body = makeRoom()) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path === '/sessions/7') {
      return { status: 200, body }
    }
    if (method === 'GET' && path === '/courses/3') {
      return { status: 200, body: { course_id: 3, name: 'IELTS Advanced R&L' } }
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
    if (method === 'GET' && path === '/courses/3') {
      return { status: 200, body: { course_id: 3, name: 'IELTS Advanced R&L' } }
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
  it('offers awards to checked-in students only, with manual fixes and absences', async () => {
    const closed = makeRoom()
    closed.session.status = 'closed'
    closed.roster[0]!.can_award = true
    closed.roster[1]!.can_award = false
    stubRoom(closed)
    renderRoom()

    expect(await screen.findByText('This class is closed')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Award points to Ada Srisai' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /present manually/ })).toBeInTheDocument()
    expect(screen.getByRole('link',{name:'Absences'})).toHaveAttribute('href','/rooms/7/absences')
  })
})

describe('Room breadcrumb', () => {
  it('links the course and marks the class as the current page', async () => {
    stubRoom()
    renderRoom()

    const nav = await screen.findByRole('navigation', { name: 'Breadcrumb' })
    const course = await within(nav).findByRole('link', { name: 'IELTS Advanced R&L' })
    expect(course).toHaveAttribute('href', '/courses/3')
    expect(within(nav).getByRole('heading', { name: 'Class 1' })).toHaveAttribute('aria-current', 'page')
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

it('shows the last rotation until its own expiry',async()=>{
  const room=makeRoom()
  room.qr.cycle_exhausted=true
  stubRoom(room)
  renderRoom()
  fireEvent.click(await screen.findByRole('button', { name: /QR Code for Check-In/ }))
  await screen.findByText('Scan with your phone camera to check in')
})
it('attempts automatic rotation only once per expired code after failure',async()=>{
  const room=makeRoom()
  room.qr.expires_at=new Date(Date.now()-2000).toISOString()
  const { calls }=stubRoom(room)
  renderRoom()
  fireEvent.click(await screen.findByRole('button', { name: /QR Code for Check-In/ }))
  await screen.findByText('Could not refresh. Try again below.')
  await new Promise(resolve=>setTimeout(resolve,80))
  expect(calls.filter(c=>c.path.endsWith('/rotate'))).toHaveLength(1)
})

it('never offers to open a cancelled class',async()=>{
 const value=makeRoom()
 value.session.status='cancelled'
 stubRoom(value)
 renderRoom()
 expect(await screen.findByText(/class is cancelled/i)).toBeVisible()
 expect(screen.queryByText(/open QR/i)).toBeNull()
})
it('keeps correction available at cap and posts only after confirming',async()=>{
 const value=makeRoom()
 Object.assign(value.roster[0]!,{can_award:false,correctable_awards:[{entry_id:42,points:7}]})
 const {calls}=stubRoom(value)
 renderRoom()
 fireEvent.click(await screen.findByRole('button',{name:/Correct 7 points/}))
 const dialog=await screen.findByRole('dialog')
 expect(calls.some(c=>c.path==='/awards/42/correct')).toBe(false)
 fireEvent.click(within(dialog).getByText('Reverse 7 points'))
 expect(await within(dialog).findByText('not stubbed')).toBeVisible()
 expect(calls.some(c=>c.path==='/awards/42/correct')).toBe(true)
})

it('pauses QR on the server and keeps the roster available',async()=>{
 const value=makeRoom()
 stubFetch((path,method)=>{
   if(path==='/sessions/7' && method==='GET') return {status:200,body:value}
   if(path==='/sessions/7/qr/pause' && method==='POST'){
     Object.assign(value.qr,{paused:true,svg:'',expires_at:''})
     return {status:200,body:{}}
   }
   return problem(404,'Unexpected request')
 })
 renderRoom()
 fireEvent.click(await screen.findByText('Pause QR'))
 expect(await screen.findByText('Resume QR')).toBeVisible()
 expect(screen.getByText('Ada Srisai')).toBeVisible()
 expect(screen.queryByText(/Scan with your phone/)).toBeNull()
})

it.each([
  ['Award points to Ben Boon','Points','14'],
  ['Mark Ben Boon present manually','Why is this manual?','Flat battery'],
])('keeps %s drafts when the roster changes',async (button,label,value) => {
  const server = makeRoom()
  stubRoom(server)
  const {client}=renderRoom()
  fireEvent.click(await screen.findByRole('button',{name:button}))
  const field = await screen.findByLabelText(label)
  fireEvent.change(field,{target:{value}})
  act(()=>{client.setQueryData(qk.room(7),{...server, roster:[],session:{...server.session,status:'closed'}})})
  expect(await screen.findByRole('alert')).toBeVisible()
  fireEvent.click(screen.getByText('Cancel'))
  const prompt=await screen.findByRole('dialog',{name:'Discard unsaved changes?'})
  fireEvent.click(within(prompt).getByText('Cancel'))
  expect((screen.getByLabelText(label) as HTMLInputElement).value).toBe(value)
})

it('lets teachers clear the award field and requires whole points within the remaining limit', async () => {
  stubRoom()
  renderRoom()
  fireEvent.click(await screen.findByRole('button', { name: 'Award points to Ada Srisai' }))
  const dialog = await screen.findByRole('dialog')
  const input = within(dialog).getByLabelText('Points')
  const submit = within(dialog).getByRole('button', { name: /Award 5 points/ })
  for (const value of ['', '2.5', '6']) {
    fireEvent.change(input, { target: { value } })
    expect(input).toHaveValue(value ? Number(value) : null)
    expect(submit).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: '3' } })
  expect(submit).toBeEnabled()
})

// F-06 regression: in a closed class a student is only awardable once
// checked in, and the manual check-in / undo wire event does not carry
// can_award. The local attendance patch alone left the points control stale
// for up to the 30s reconciliation poll; the stream must refetch instead.
describe('Room stream manual attendance in a closed class (F-06)', () => {
  it('refreshes can_award from the server after a manual check-in and its undo', async () => {
    let server = makeRoom()
    server.session.status = 'closed'
    server.roster[1]!.checked_in = false
    server.roster[1]!.can_award = false
    const { calls } = stubServerRoom(() => server)
    renderRoom()

    await screen.findByText('This class is closed')
    expect(screen.queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument()
    const source = await streamInstance()

    server = structuredClone(server)
    server.roster[1]!.checked_in = true
    server.roster[1]!.checkin_source = 'manual'
    server.roster[1]!.can_award = true
    server.session.checked_in = 2
    const getsBeforeCheckIn = roomGETs(calls)
    act(() => {
      source.emitCheckin({
        student_id: 'stu-2',
        source: 'manual',
        checked_in_at: new Date().toISOString(),
        added_by: 'Teacher Two',
      })
    })
    expect(await screen.findByRole('button', { name: 'Award points to Ben Boon' })).toBeInTheDocument()
    expect(roomGETs(calls)).toBeGreaterThan(getsBeforeCheckIn)

    server = structuredClone(server)
    server.roster[1]!.checked_in = false
    server.roster[1]!.checkin_source = undefined
    server.roster[1]!.can_award = false
    server.session.checked_in = 1
    const getsBeforeUndo = roomGETs(calls)
    act(() => {
      source.emitCheckin({ student_id: 'stu-2', removed_by: 'Teacher Two' })
    })
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Award points to Ben Boon' })).not.toBeInTheDocument(),
    )
    expect(roomGETs(calls)).toBeGreaterThan(getsBeforeUndo)
  })
})

it('reuses the award operation after a failed response', async () => {
  const { calls } = stubFetch((path, method) => {
    if (method === 'GET' && path === '/sessions/7') return { status: 200, body: makeRoom() }
    return problem(503, 'Response lost')
  })
  renderRoom()
  fireEvent.click(await screen.findByRole('button', { name: 'Award points to Ada Srisai' }))
  const submit = within(await screen.findByRole('dialog')).getByRole('button', { name: /Award \d+ points/ })
  fireEvent.click(submit)
  await screen.findByText('Response lost')
  fireEvent.click(submit)
  await screen.findByText('Response lost')
  const writes = calls.filter(c => c.path.endsWith('/awards'))
  expect(writes).toHaveLength(2)
  expect(writes[0]?.body).toMatchObject({ operation_id: expect.any(String) })
  expect(writes[1]?.body).toEqual(writes[0]?.body)
})

it('opens a closed class once and dismisses the QR without ending attendance', async () => {
  const value = makeRoom()
  value.session.status = 'closed'
  const { calls } = stubFetch((path, method) => {
    if (method === 'GET' && path === '/sessions/7') return { status: 200, body: value }
    if (method === 'POST' && path === '/sessions/7/open') return { status: 200, body: makeRoom() }
    return problem(404, 'unexpected request')
  })
  renderRoom()
  fireEvent.click(await screen.findByRole('button', { name: /QR Code for Check-In/ }))
  expect(await screen.findByRole('img', {name: 'Class check-in QR code'})).toBeVisible()
  fireEvent.click(screen.getByRole('button', {name: 'Close'}))
  const show = await screen.findByRole('button', {name: /QR Code for Check-In/})
  await waitFor(() => expect(show).toHaveFocus())
  fireEvent.click(show)
  expect(await screen.findByRole('dialog')).toBeVisible()
  fireEvent.keyDown(document, {key:'Escape'})
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(calls.filter(c => c.method === 'POST').map(c => c.path)).toEqual(['/sessions/7/open'])
})

import { act, fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem, type StubResponse } from '../test/fetch-stub'
import { LedgerRoute } from './ledger'

function entry(entry_id: number, description: string, points: number, at: string) {
  return {
    entry_id,
    student_id: 'stu-1',
    points,
    origin: 'class' as const,
    description,
    at,
  }
}

function ledgerBody(month: string, entries: ReturnType<typeof entry>[], total: number) {
  return {
    student_id: 'stu-1',
    wcode: 'W240567',
    full_name: 'Payton Rodboon',
    balance: 120,
    month,
    months: ['2026-11', '2026-10'],
    entries,
    total,
  }
}

const novEntry = entry(1, 'November award', 50, '2026-11-02T10:00:00')
const octEntry = entry(2, 'October award', 30, '2026-10-02T10:00:00')

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((res) => {
    resolve = res
  })
  return { promise, resolve }
}

function renderLedger() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/students/stu-1']}>
        <Routes>
          <Route path="/students/:studentId" element={<LedgerRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function ledgerCalls(calls: Array<{ path: string }>) {
  return calls.filter((c) => c.path.startsWith('/students/stu-1/ledger'))
}

describe('LedgerRoute month switching', () => {
  it('keeps header, pills and previous rows mounted while the next month loads', async () => {
    const oct = deferred<StubResponse>()
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/students/stu-1/ledger')) {
        if (path.includes('month=2026-10')) return oct.promise
        return { status: 200, body: ledgerBody('2026-11', [novEntry], 50) }
      }
      return problem(404, 'not stubbed')
    })
    const { container } = renderLedger()

    expect(await screen.findByText('November award')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Payton Rodboon' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Oct 2026' }))

    // Still mounted with previous data, new pill already pressed, loading cue shown.
    expect(screen.getByRole('heading', { name: 'Payton Rodboon' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Oct 2026' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: 'Nov 2026' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByText('November award')).toBeInTheDocument()
    expect(screen.getByText(/Loading Oct 2026/)).toBeInTheDocument()
    const busy = container.querySelector('[aria-busy="true"]')
    expect(busy).not.toBeNull()
    expect(busy?.className).toContain('opacity-50')

    await act(async () => {
      oct.resolve({ status: 200, body: ledgerBody('2026-10', [octEntry], 30) })
    })

    expect(await screen.findByText('October award')).toBeInTheDocument()
    expect(screen.queryByText('November award')).not.toBeInTheDocument()
    expect(screen.queryByText(/Loading Oct 2026/)).not.toBeInTheDocument()
    expect(container.querySelector('[aria-busy="true"]')).toBeNull()
  })

  it('issues no second ledger request when the already-displayed month is clicked', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/students/stu-1/ledger')) {
        return { status: 200, body: ledgerBody('2026-11', [novEntry], 50) }
      }
      return problem(404, 'not stubbed')
    })
    renderLedger()

    expect(await screen.findByText('November award')).toBeInTheDocument()
    expect(ledgerCalls(calls)).toHaveLength(1)

    fireEvent.click(screen.getByRole('button', { name: 'Nov 2026' }))
    await act(async () => {})

    expect(ledgerCalls(calls)).toHaveLength(1)
    expect(screen.getByText('November award')).toBeInTheDocument()
  })

  it('renders the empty state for a month with no entries', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/students/stu-1/ledger')) {
        return { status: 200, body: ledgerBody('2026-11', [], 0) }
      }
      return problem(404, 'not stubbed')
    })
    renderLedger()

    expect(await screen.findByText('No points yet this month.')).toBeInTheDocument()
  })

  it('keeps an open AdjustForm and its typed values across a month switch', async () => {
    const oct = deferred<StubResponse>()
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/students/stu-1/ledger')) {
        if (path.includes('month=2026-10')) return oct.promise
        return { status: 200, body: ledgerBody('2026-11', [novEntry], 50) }
      }
      if (method === 'GET' && path === '/points/presets') {
        return { status: 200, body: { presets: [] } }
      }
      return problem(404, 'not stubbed')
    })
    renderLedger()

    expect(await screen.findByText('November award')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Adjust' }))
    const points = screen.getByPlaceholderText('-100')
    const reason = screen.getByPlaceholderText('Bad behavior')
    fireEvent.change(points, { target: { value: '-100' } })
    fireEvent.change(reason, { target: { value: 'Bad behavior' } })

    fireEvent.click(screen.getByRole('button', { name: 'Oct 2026' }))

    // Form is still mounted (same node values) while October is in flight.
    expect(screen.getByPlaceholderText('-100')).toHaveValue(-100)
    expect(screen.getByPlaceholderText('Bad behavior')).toHaveValue('Bad behavior')
    expect(screen.getByRole('heading', { name: 'Payton Rodboon' })).toBeInTheDocument()

    await act(async () => {
      oct.resolve({ status: 200, body: ledgerBody('2026-10', [octEntry], 30) })
    })

    expect(await screen.findByText('October award')).toBeInTheDocument()
    expect(screen.getByPlaceholderText('-100')).toHaveValue(-100)
    expect(screen.getByPlaceholderText('Bad behavior')).toHaveValue('Bad behavior')
  })
})
import {useNavigate} from 'react-router-dom'
it('staff probe back while editing',async()=>{
 const {calls}=stubFetch((p)=>{
  if(p==='/students/b/ledger')return new Promise<StubResponse>(()=>{})
  if(p==='/students/a/ledger')return {status:200,body:{student_id:'a',full_name:'Student Alpha',wcode:'A',months:['2026-12'],month:'2026-12',balance:100,entries:[],total:0}}
  return {status:200,body:{presets:[]}}
 })
 function HistoryBack(){const nav=useNavigate();return <button onClick={()=>nav(-1)}>History back</button>}
 const c=new QueryClient({defaultOptions:{queries:{retry:false}}})
 render(<QueryClientProvider client={c}><MemoryRouter initialEntries={['/students/b','/students/a']}><HistoryBack/><Routes><Route path="/students/:studentId" element={<LedgerRoute/>}/></Routes></MemoryRouter></QueryClientProvider>)
 await screen.findByText('Student Alpha')
 fireEvent.click(screen.getByText('Adjust'))
 fireEvent.change(screen.getByLabelText('Points'),{target:{value:'-25'}})
 fireEvent.change(screen.getByLabelText('Reason'),{target:{value:'Correction for Alpha'}})
 fireEvent.click(screen.getByText('History back'))
 await screen.findByText(/Loading/)
 // S01: while B's identity is unresolved the previous student is not
 // presented as the current identity, and no adjustment form (hence no
 // Save) is offered for B. The typed Alpha draft is gone with the form.
 expect(screen.queryByText('Student Alpha')).not.toBeInTheDocument()
 expect(screen.queryByRole('button',{name:'Save adjustment'})).not.toBeInTheDocument()
 expect(screen.queryByRole('button',{name:'Adjust'})).not.toBeInTheDocument()
 await act(async()=>{await new Promise(r=>setTimeout(r,25))})
 expect(calls.filter(c=>c.method==='POST')).toEqual([])
})

it('exports the month actually loaded and shows the actor and running balance',async()=>{
 stubFetch(()=>({status:200,body:ledgerBody('2026-11',[Object.assign({},novEntry,{actor_name:'Teacher Ada',balance_after:72})],50)}))
 renderLedger()
 expect(await screen.findByText('Export CSV')).toHaveAttribute('href','/api/v1/students/stu-1/ledger.csv?month=2026-11')
 expect(screen.getByText(/Teacher Ada/)).toHaveTextContent('Balance 72')
 expect(screen.getByText(/Opening balance 22/)).toBeVisible()
})

it('opens the original month beyond recent pills and focuses the loaded entry', async () => {
  stubFetch(path => {
    if (path.includes('month=2025-11')) return {status:200,body:ledgerBody('2025-11',[entry(9,'Original award',10,'2025-10-31T18:00:00Z')],10)}
    const correction = {...novEntry, corrects_entry_id:9, corrects_month:'2025-11'}
    return {status:200,body:ledgerBody('2026-11',[correction],-10)}
  })
  renderLedger()
  const link = await screen.findByRole('link',{name:/corrects entry 9/})
  expect(link).toHaveAttribute('href','/students/stu-1?month=2025-11#entry-9')
  fireEvent.click(link)
  expect((await screen.findByText('Original award')).closest('li')).toHaveFocus()
  expect(screen.getByRole('button',{name:'Nov 2025'})).toHaveAttribute('aria-pressed','true')
})

it('keeps manual text on declined preset replacement and failed month fetch',async()=>{
 stubFetch(path=>{
   if(path.includes('month=2026-10')) return problem(500,'Month unavailable.')
   if(path==='/points/presets')return {status:200,body:{presets:[{preset_id:1,points:3,reason:'Bonus'}]}}
   return {status:200,body:ledgerBody('2026-11',[novEntry],50)}
 })
 renderLedger()
 fireEvent.click(await screen.findByText('Adjust'))
 const reason=screen.getByLabelText('Reason')
 fireEvent.change(reason,{target:{value:'Manual correction'}})
 fireEvent.change(await screen.findByLabelText('Preset'),{target:{value:'1'}})
 fireEvent.keyDown(await screen.findByText('Discard changes'),{key:'Escape'})
 expect(reason).toHaveValue('Manual correction')
 fireEvent.click(screen.getByRole('button',{name:'Oct 2026'}))
 expect(await screen.findByText('Month unavailable.')).toBeVisible()
 expect(screen.getByLabelText('Reason')).toHaveValue('Manual correction')
 expect(screen.queryByText('November award')).toBeNull()
})

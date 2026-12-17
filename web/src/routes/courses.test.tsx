import { meQuery } from '../shared/api/ops/session'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { CoursesRoute } from './courses'

function renderCourses() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(meQuery.queryKey, {permissions: ['class_attendance']})
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/courses']}>
        <CoursesRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('Courses rows', () => {
  it('makes the whole row a link to the course class list, never straight to a room', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses?')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 1,
                name: 'ACT Science PPP (Oct - Dec 2026)',
                cycle_start: '2026-11-24',
                cycle_end: '2027-01-05',
                cycle_state: 'in_cycle',
                enrolled: 6,
                is_active: true,
                teacher: 'Pi Johm',
                live_session_id: 42,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderCourses()

    const row = await screen.findByRole('link', { name: /ACT Science PPP/ })
    expect(row).toHaveAttribute('href', '/courses/1')
    expect(row).toHaveTextContent('View classes')
    expect(row).toHaveTextContent('Live')
    expect(row).not.toHaveTextContent('In cycle')
    expect(screen.queryByText('Cycle')).toBeNull()
    expect(screen.queryByText('Join room')).toBeNull()
    expect(screen.queryByText('Start class')).toBeNull()
  })

  it('still opens the class list for a course with no session yet', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses?')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 2,
                name: 'Future Course',
                cycle_start: '2027-02-01',
                cycle_end: '2027-03-01',
                cycle_state: 'upcoming',
                enrolled: 0,
                is_active: true,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderCourses()

    const row = await screen.findByRole('link', { name: /Future Course/ })
    expect(row).toHaveAttribute('href', '/courses/2')
    expect(screen.getByText('View classes')).toBeInTheDocument()
  })
})

it('filters live classes while retaining the course link and full list', async () => {
  const dates = { cycle_start: '2026-01-01', cycle_end: '2026-12-31', enrolled: 5, cycle_state: 'in_cycle' }
  stubFetch(path => ({ status: 200, body: { courses: [
    { ...dates, name: 'Math', course_id: 10, live_session_id: 1 },
    { ...dates, name: 'Verbal', course_id: 20 },
  ].filter(row => !path.includes('live=true') || 'live_session_id' in row), total: path.includes('live=true') ? 1 : 2, truncated: false } }))
  renderCourses()
  await screen.findByText('Verbal')
  fireEvent.click(screen.getByRole('button', { name: 'Live now' }))
  await waitFor(() => expect(screen.queryByText('Verbal')).toBeNull())
  expect(screen.queryByText('Join room')).toBeNull()
  expect(screen.getByRole('link', { name: /Math/ })).toHaveAttribute('href', '/courses/10')
  fireEvent.click(screen.getByRole('button', { name: 'All courses' }))
  expect(await screen.findByText('Verbal')).toBeInTheDocument()
})

it('opens the class list for a scheduled class with no Start class shortcut',async()=>{
 stubFetch(()=>({status:200,body:{courses:[{course_id:3,name:'Music',next_session_id:9,cycle_start:'2026-01-01',cycle_end:'2026-12-31',cycle_state:'in_cycle'}],total:1}}))
 renderCourses()
 expect(await screen.findByRole('link',{name:/Music/})).toHaveAttribute('href','/courses/3')
 expect(screen.queryByText('Start class')).toBeNull()
})

it('restores shared attendance filters',async()=>{
 stubFetch(()=>({status:200,body:{courses:[],total:0,permissions:[]}}))
 render(<QueryClientProvider client={new QueryClient()}><MemoryRouter initialEntries={['/courses?query=physics&live=1']}><CoursesRoute/></MemoryRouter></QueryClientProvider>)
 expect(screen.getByRole('searchbox')).toHaveValue('physics')
 expect(screen.getByRole('button',{name:/Live/})).toHaveAttribute('aria-pressed','true')
})

it('uses whole-row links without room shortcuts even with attendance permission',async()=>{
 const client=new QueryClient()
 client.setQueryData(meQuery.queryKey,{permissions:['class_attendance']})
 stubFetch(()=>({status:200,body:{courses:[{course_id:4,name:'English',cycle_start:'2026-10-01',cycle_end:'2027-01-01',live_session_id:7}],total:1}}))
 render(<QueryClientProvider client={client}><MemoryRouter><CoursesRoute/></MemoryRouter></QueryClientProvider>)
 expect(await screen.findByRole('link',{name:/English/})).toHaveAttribute('href','/courses/4')
 expect(screen.queryByText('Join room')).toBeNull()
 expect(screen.queryByText('Start class')).toBeNull()
})

it('searches all pages and returns to page one for a Thai query', async () => {
  const { calls } = stubFetch(path => {
    const params = new URLSearchParams(path.split('?')[1])
    const page = Number(params.get('page'))
    const total = params.get('q') ? 1 : 53
    const courses = Array.from({length: total}, (_, i) => ({
      course_id: i + 1, name: total === 1 ? 'ภาษาไทย' : 'Course ' + (i + 1),
      cycle_start: '2026-01-01', cycle_end: '2026-12-31', enrolled: 5, cycle_state: 'in_cycle',
    })).slice((page - 1) * 10, page * 10)
    return {status: 200, body: {courses, total}}
  })
  renderCourses()
  expect(await screen.findByText('Showing 1–10 of 53')).toBeVisible()
  fireEvent.click(screen.getByRole('button', {name: 'Page 6'}))
  expect(await screen.findByText('Showing 51–53 of 53')).toBeVisible()
  fireEvent.change(screen.getByRole('searchbox'), {target: {value: 'ไทย'}})
  expect(await screen.findByText('ภาษาไทย')).toBeVisible()
  expect(calls.at(-1)?.path).toContain('page=1')
  expect(screen.queryByText('Next')).toBeNull()
})

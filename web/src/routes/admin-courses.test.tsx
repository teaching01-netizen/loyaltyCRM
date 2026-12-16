import { meQuery } from '../shared/api/ops/session'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AdminCoursesRoute, EnrolRoute } from './admin-courses'

function renderAdminCourses() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(meQuery.queryKey, {permissions:['course','campaign','class_attendance']})
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/admin/courses']}>
        <AdminCoursesRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AdminCourses rows', () => {
  it('stretches the course-name link across the row to the enrol page', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 7,
                name: 'ACT Science PPP (Oct - Dec 2026)',
                cycle_start: '2026-11-24',
                cycle_end: '2027-01-05',
                cycle_state: 'in_cycle',
                enrolled: 6,
                is_active: true,
                teacher: 'Pi Johm',
                next_session_id: 42,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()

    const name = await screen.findByRole('link', { name: /ACT Science PPP/ })
    expect(name).toHaveAttribute('href', '/admin/courses/7/enrol')
    // The stretched pseudo-element is what makes the whole row tappable;
    // without it the link only covers the name text itself.
    expect(name.className).toContain('after:absolute')
    expect(name.className).toContain('after:inset-0')
    // Row actions stay separate and clickable above the stretched link.
    expect(screen.getByRole('link', { name: 'Open room' })).toHaveAttribute('href', '/rooms/42')
    expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Archive/ })).toBeInTheDocument()
    // The row names the teacher, the derived cycle, and the enrolment count.
    const rowText = name.parentElement?.textContent ?? ''
    expect(rowText).toContain('Pi Johm')
    expect(rowText).toContain('6 enrolled')
    expect(rowText).toContain('In cycle')
    const pill = screen.getByText('Active', { selector: 'span.rounded-pill' })
    expect(pill.className).toContain('rounded-pill')
    expect(pill.className).toContain('bg-tealsoft')
    expect(pill.className).toContain('text-tealdeep')
  })

  it('shows an inactive course with the Inactive pill, no-teacher marker, and ended cycle', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 9,
                name: 'Old Course',
                cycle_start: '2025-01-06',
                cycle_end: '2025-03-02',
                cycle_state: 'ended',
                enrolled: 0,
                is_active: false,
              },
            ],
            total: 1,
            truncated: false,
          },
        }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()

    const name = await screen.findByRole('link', { name: /Old Course/ })
    const rowText = name.parentElement?.textContent ?? ''
    expect(rowText).toContain('No teacher')
    expect(rowText).toContain('Ended')
    const pill = screen.getByText('Inactive', { selector: 'span.rounded-pill' })
    expect(pill.className).toContain('rounded-pill')
    expect(pill.className).toContain('bg-subtle')
    expect(pill.className).toContain('text-secondary')
    expect(pill.className).not.toContain('bg-tealsoft')
    expect(screen.getByRole('button', { name: /Restore/ })).toBeInTheDocument()
  })

  it('sends status and cycle-start range filters to the list endpoint', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses')) {
        return { status: 200, body: { courses: [], total: 0, truncated: false } }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()
    await screen.findByLabelText('Status')

    fireEvent.change(screen.getByLabelText('Status'), { target: { value: 'inactive' } })
    await waitFor(() =>
      expect(calls.some((call) => call.path.includes('status=inactive'))).toBe(true),
    )

    fireEvent.change(screen.getByLabelText('Starts from'), { target: { value: '2026-12-01' } })
    await waitFor(() =>
      expect(calls.some((call) => call.path.includes('from=2026-12-01'))).toBe(true),
    )

    await screen.findByText('No courses match these filters.')
    fireEvent.change(screen.getByLabelText('Starts to'), { target: { value: '2026-12-31' } })
    await waitFor(() =>
      expect(
        calls.some(
          (call) =>
            call.path.includes('status=inactive') &&
            call.path.includes('from=2026-12-01') &&
            call.path.includes('to=2026-12-31'),
        ),
      ).toBe(true),
    )
  })

  it('orders the new-course form Active first, Starts and Ends on one row, participation limit last', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path.startsWith('/courses')) {
        return { status: 200, body: { courses: [], total: 0, truncated: false } }
      }
      if (method === 'GET' && path.startsWith('/campaigns')) {
        return { status: 200, body: { campaigns: [] } }
      }
      if (method === 'GET' && path.startsWith('/teachers')) {
        return { status: 200, body: { teachers: [] } }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()

    fireEvent.click(await screen.findByRole('button', { name: 'New course' }))
    const dialog = await screen.findByRole('dialog', { name: /New course/ })

    await within(dialog).findByLabelText('Attendance campaign')
    const expected = [
      'Active',
      'Name',
      'Detail',
      'Starts',
      'Ends',
      'Course image',
      'Teacher',
      'Enrolment campaign',
      'Attendance campaign',
      'Other campaigns',
      'Classes',
      'Participation limit',
    ]
    const labels = Array.from(dialog.querySelectorAll('label'))
      .map((el) => el.textContent?.trim() ?? '')
      .filter((text) => expected.includes(text))
    expect(labels).toEqual(expected)

    // Starts and Ends share one two-column row container.
    const starts = within(dialog).getByLabelText('Starts')
    const ends = within(dialog).getByLabelText('Ends')
    const row = starts.closest('div.grid-cols-2')
    expect(row).not.toBeNull()
    expect(ends.closest('div.grid-cols-2')).toBe(row)
  })

  it('opens Edit in a dialog with the clicked course values, then the next course without stale campaign preselect', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/courses/7/campaigns') {
        return {
          status: 200,
          body: { attendance_campaign_id: 11, enrollment_campaign_id: 21, other_campaign_ids: [31] },
        }
      }
      if (method === 'GET' && path === '/courses/8/campaigns') {
        return {
          status: 200,
          body: { attendance_campaign_id: 12, enrollment_campaign_id: null, other_campaign_ids: [] },
        }
      }
      if (method === 'GET' && path.startsWith('/courses')) {
        return {
          status: 200,
          body: {
            courses: [
              {
                course_id: 7,
                name: 'ACT Science PPP (Oct - Dec 2026)',
                detail: 'Alpha detail',
                cycle_start: '2026-11-24',
                cycle_end: '2027-01-05',
                cycle_state: 'in_cycle',
                enrolled: 6,
                is_active: true,
                teacher: 'Pi Johm',
                teacher_id: 't1',
              },
              {
                course_id: 8,
                name: 'Beta Course',
                detail: 'Beta detail',
                cycle_start: '2026-12-01',
                cycle_end: '2027-01-10',
                cycle_state: 'in_cycle',
                enrolled: 2,
                is_active: true,
                teacher: 'Pi Johm',
                teacher_id: 't1',
              },
            ],
            total: 2,
            truncated: false,
          },
        }
      }
      if (method === 'GET' && path.startsWith('/campaigns')) {
        return {
          status: 200,
          body: {
            campaigns: [
              { campaign_id: 11, name: 'Attendance Alpha', kind: 'attendance', points: 10 },
              { campaign_id: 12, name: 'Attendance Beta', kind: 'attendance', points: 20 },
              { campaign_id: 21, name: 'Enrol Alpha', kind: 'enrollment', points: 5 },
              { campaign_id: 22, name: 'Enrol Beta', kind: 'enrollment', points: 15 },
              { campaign_id: 31, name: 'Other Alpha', kind: 'normal', points: 7 },
              { campaign_id: 32, name: 'Other Beta', kind: 'specify_course', points: 9 },
            ],
          },
        }
      }
      if (method === 'GET' && path.startsWith('/teachers')) {
        return { status: 200, body: { teachers: [{ user_id: 't1', full_name: 'Pi Johm' }] } }
      }
      return problem(404, 'not stubbed')
    })
    renderAdminCourses()

    fireEvent.click((await screen.findAllByRole('button', { name: 'Edit' }))[0] as HTMLElement)
    const dialog = await screen.findByRole('dialog', { name: /Edit course/ })
    expect(within(dialog).getByLabelText('Name')).toHaveValue('ACT Science PPP (Oct - Dec 2026)')
    expect(within(dialog).getByLabelText('Detail')).toHaveValue('Alpha detail')
    await waitFor(() =>
      expect(within(dialog).getByLabelText('Attendance campaign')).toHaveValue('11'),
    )
    expect(within(dialog).getByLabelText('Enrolment campaign')).toHaveValue('21')
    expect(within(dialog).getByLabelText('Teacher')).toHaveValue('t1')
    // Active is the first checkbox now; the Other-campaign boxes follow it.
    const otherCheckboxes = within(dialog).getAllByRole('checkbox')
    expect(otherCheckboxes[0]).toBeChecked()
    expect(otherCheckboxes[1]).toBeChecked()
    expect(otherCheckboxes[2]).not.toBeChecked()
    await waitFor(() => expect(within(dialog).getByLabelText('Name')).toHaveFocus())

    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1] as HTMLElement)
    const second = await screen.findByRole('dialog', { name: /Edit course/ })
    expect(within(second).getByLabelText('Name')).toHaveValue('Beta Course')
    expect(within(second).getByLabelText('Detail')).toHaveValue('Beta detail')
    // The preselect ref must not survive the switch: Beta shows its own
    // attendance campaign, no enrolment campaign, and no other campaigns.
    await waitFor(() =>
      expect(within(second).getByLabelText('Attendance campaign')).toHaveValue('12'),
    )
    expect(within(second).getByLabelText('Enrolment campaign')).toHaveValue('')
    const secondCheckboxes = within(second).getAllByRole('checkbox')
    expect(secondCheckboxes[0]).toBeChecked()
    expect(secondCheckboxes[1]).not.toBeChecked()
    expect(secondCheckboxes[2]).not.toBeChecked()
    expect(within(second).getByRole('button', { name: /Save course/ })).not.toBeDisabled()
  })
})
function staffProbe(fail:boolean) {
 let current=11
 const {calls}=stubFetch((p,m,b)=>{
 if(m==='PUT'){current=(b as any).attendance_campaign_id;return {status:200,body:{}}}
 if(p==='/courses/7/campaigns')return fail?problem(500,'lookup unavailable'):{status:200,body:{attendance_campaign_id:current,enrollment_campaign_id:21,other_campaign_ids:[31]}}
 if(p.startsWith('/courses'))return {status:200,body:{courses:[{course_id:7,name:'Staff probe',cycle_start:'2026-11-24',cycle_end:'2027-01-05',cycle_state:'in_cycle',enrolled:6,is_active:true}],total:1,truncated:false}}
 if(p.startsWith('/campaigns'))return {status:200,body:{campaigns:[{campaign_id:11,name:'Alpha',kind:'attendance',points:10},{campaign_id:12,name:'Beta',kind:'attendance',points:20}]}}
 return {status:200,body:{teachers:[]}}
 })
 const client=new QueryClient({defaultOptions:{queries:{retry:false,staleTime:30000}}})
  client.setQueryData(meQuery.queryKey, {permissions:['course','campaign','class_attendance']})
 render(<QueryClientProvider client={client}><MemoryRouter><AdminCoursesRoute/></MemoryRouter></QueryClientProvider>)
 return {client,calls}
}
it('staff probe failed lookup',async()=>{
 const {client,calls}=staffProbe(true)
 fireEvent.click(await screen.findByRole('button',{name:'Edit'}))
 const save=await screen.findByRole('button',{name:/Save course/})
 await waitFor(()=>expect(client.getQueryState(['course-campaigns',7])?.status).toBe('error'))
 const name = screen.getByLabelText('Name')
 fireEvent.change(name,{target:{value:'Retain this course'}})
 fireEvent.click(screen.getByText('Cancel'))
 const prompt = await screen.findByRole('dialog',{name:'Discard unsaved changes?'})
 fireEvent.click(within(prompt).getByText('Cancel'))
 expect(name).toHaveValue('Retain this course')
 expect(save).toBeDisabled()
 fireEvent.click(save)
 await new Promise(resolve=>setTimeout(resolve,60))
 expect(calls.filter(c=>c.method==='PUT').map(c=>c.body)).toEqual([])
})
it('staff probe immediate reopen',async()=>{
 const {calls}=staffProbe(false)
 fireEvent.click(await screen.findByRole('button',{name:'Edit'}))
 await waitFor(()=>expect(screen.getByLabelText('Attendance campaign')).toHaveValue('11'))
 fireEvent.change(screen.getByLabelText('Attendance campaign'),{target:{value:'12'}})
 fireEvent.click(screen.getByRole('button',{name:/Save course/}))
 await waitFor(()=>expect(calls.find(c=>c.method==='PUT')?.body).toMatchObject({attendance_campaign_id:12}))
 await waitFor(()=>expect(screen.queryByRole('dialog')).toBeNull())
 fireEvent.click(await screen.findByRole('button',{name:'Edit'}))
 await screen.findByDisplayValue(/Alpha|Beta/)
 expect(screen.getByLabelText('Attendance campaign')).toHaveValue('12')
})
it('staff probe dirty refetch does not advance loaded revision (S03)', async () => {
  let links: Record<string, unknown> = {
    attendance_campaign_id: 11,
    enrollment_campaign_id: 21,
    other_campaign_ids: [31],
    link_revision: 'a:11|e:21|o:31',
  }
  const { calls } = stubFetch((path, method) => {
    if (method === 'PUT') return { status: 200, body: {} }
    if (path === '/courses/7/campaigns') return { status: 200, body: links }
    if (path.startsWith('/courses')) {
      return {
        status: 200,
        body: {
          courses: [
            {
              course_id: 7,
              name: 'Staff probe',
              cycle_start: '2026-11-24',
              cycle_end: '2027-01-05',
              cycle_state: 'in_cycle',
              enrolled: 6,
              is_active: true,
            },
          ],
          total: 1,
          truncated: false,
        },
      }
    }
    if (path.startsWith('/campaigns')) {
      return {
        status: 200,
        body: {
          campaigns: [
            { campaign_id: 11, name: 'Att Alpha', kind: 'attendance', points: 10 },
            { campaign_id: 12, name: 'Att Beta', kind: 'attendance', points: 20 },
            { campaign_id: 99, name: 'Att Gamma', kind: 'attendance', points: 30 },
            { campaign_id: 21, name: 'Enrol Alpha', kind: 'enrollment', points: 5 },
            { campaign_id: 22, name: 'Enrol Beta', kind: 'enrollment', points: 15 },
            { campaign_id: 31, name: 'Other Alpha', kind: 'normal', points: 7 },
          ],
        },
      }
    }
    return { status: 200, body: { teachers: [] } }
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(meQuery.queryKey, {permissions:['course','campaign','class_attendance']})
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <AdminCoursesRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
  await waitFor(() => expect(screen.getByLabelText('Attendance campaign')).toHaveValue('11'))

  // The coordinator edits attendance (dirty); enrolment stays untouched.
  fireEvent.change(screen.getByLabelText('Attendance campaign'), { target: { value: '12' } })

  // Someone else saves server-side, and a refetch brings their links and
  // their revision. Untouched groups take the new values, attendance
  // keeps the coordinator's edit, and the loaded revision must not move.
  links = {
    attendance_campaign_id: 99,
    enrollment_campaign_id: 22,
    other_campaign_ids: [],
    link_revision: 'a:99|e:22|o:',
  }
  await client.invalidateQueries({ queryKey: ['course-campaigns', 7] })
  await waitFor(() => expect(screen.getByLabelText('Enrolment campaign')).toHaveValue('22'))
  expect(screen.getByLabelText('Attendance campaign')).toHaveValue('12')

  fireEvent.click(screen.getByRole('button', { name: /Save course/ }))
  await waitFor(() => expect(calls.find((c) => c.method === 'PUT')).toBeTruthy())
  const putBody = calls.find((c) => c.method === 'PUT')?.body as Record<string, unknown>
  expect(putBody).toMatchObject({
    attendance_campaign_id: 12,
    expected_link_revision: 'a:11|e:21|o:31',
  })
  expect(putBody).not.toHaveProperty('enrollment_campaign_id')
})

it('pages student lookup results on enrolment',async()=>{
 const students=Array.from({length:20},(_,i)=>({student_id:String(i),full_name:'Student '+i,wcode:'W'+(100000+i)}))
 stubFetch(path=>({status:200,body:{permissions:['course'],total:20,students:path.startsWith('/students')?students.slice(0,10):[]}}))
 render(<QueryClientProvider client={new QueryClient()}><MemoryRouter initialEntries={['/admin/courses/7/enrol?query=Stu']}>
   <Routes><Route path="/admin/courses/:courseId/enrol" element={<EnrolRoute/>}/></Routes>
 </MemoryRouter></QueryClientProvider>)
 expect(await screen.findByText('Showing 1–10 of 20')).toBeVisible()
})

// Regression: a non-numeric course id disabled the enrolments query, which
// left the status gate on "Loading enrolments" forever instead of saying the
// address is invalid like the other detail routes do.
it('rejects a malformed course address on enrolment instead of loading forever', async () => {
  const { calls } = stubFetch((path) => problem(404, 'not stubbed: ' + path))
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/admin/courses/not-a-number/enrol']}>
        <Routes>
          <Route path="/admin/courses/:courseId/enrol" element={<EnrolRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  expect(await screen.findByText('That course address is not valid.')).toBeVisible()
  expect(screen.queryByText(/Loading enrolments/)).toBeNull()
  expect(screen.getByRole('link', { name: /Back to Courses/ })).toHaveAttribute('href', '/admin/courses')
  expect(calls.filter((c) => c.path.includes('/courses/'))).toEqual([])
})

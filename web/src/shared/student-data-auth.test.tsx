import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { pocketClient } from '../test/mount-pocket'
import { StudentPocketProvider, useStudentHomeInterest, useStudentPocket } from './student-data'

function HomeProbe() {
  useStudentHomeInterest()
  const { home } = useStudentPocket()
  return <p>{home.isError ? 'home-error' : home.isPending ? 'home-pending' : 'home-ok'}</p>
}

function renderProbe(meStatus: number) {
  stubFetch((path, method) => {
    if (method === 'GET' && path === '/student/me')
      return meStatus === 200
        ? { status: 200, body: { student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: 0 }, classes: [] } }
        : problem(meStatus, meStatus === 401 ? 'unauthenticated' : 'boom', meStatus === 401 ? 'UNAUTHENTICATED' : 'INTERNAL')
    if (method === 'GET' && path === '/student/rewards') return { status: 200, body: { balance: 0, rewards: [] } }
    if (method === 'GET' && path === '/student/bag')
      return {
        status: 200,
        body: {
          student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: 0 },
          months: [],
          month: '',
          entries: [],
          bag: [],
        },
      }
    return problem(404, 'not stubbed')
  })
  return render(
    <QueryClientProvider client={pocketClient()}>
      <MemoryRouter initialEntries={['/student']}>
        <StudentPocketProvider kind={{ type: 'login' }}>
          <Routes>
            <Route path="/student" element={<HomeProbe />} />
            <Route path="/student/login" element={<h1>Student login</h1>} />
          </Routes>
        </StudentPocketProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('useStudentPocket home errors', () => {
  it('redirects to student login on a 401', async () => {
    renderProbe(401)
    await screen.findByRole('heading', { name: 'Student login' })
  })

  it('does not redirect on a 500', async () => {
    renderProbe(500)
    await screen.findByText('home-error')
    expect(screen.queryByRole('heading', { name: 'Student login' })).toBeNull()
    expect(screen.getByText('home-error')).toBeInTheDocument()
  })
})

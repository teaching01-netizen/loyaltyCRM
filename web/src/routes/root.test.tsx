import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { StudentPocketProvider } from '../shared/student-data'
import { StudentRewardsRoute } from './student-rewards'
import { StudentLoginRoute } from './student-login'
import { RootRoute } from './root'

function renderRoot() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <RootRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

function renderRouted(route = '/') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/" element={<RootRoute />} />
          <Route path="/student/login" element={<StudentLoginRoute />} />
          <Route path="/student/rewards" element={<StudentPocketProvider kind={{ type: 'login' }}><StudentRewardsRoute /></StudentPocketProvider>} />
          <Route path="/student" element={<p>Student home</p>} />
          <Route path="/student/courses/32" element={<p>Course 32</p>} />
          <Route path="/courses" element={<p>Courses home</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('RootRoute', () => {
  it('opens the student sign-in page for a signed-out visitor, with no staff link', async () => {
    stubFetch(path => path === '/student/me' ? problem(401, 'no session') : problem(401, 'no staff'))
    renderRouted('/')
    expect(await screen.findByLabelText('Student number')).toBeVisible()
    expect(screen.queryByText('Staff sign in')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Scan a QR code' })).not.toBeInTheDocument()
  })

  it.each([['/', 'Student home'], ['/student/login?next=courses/32', 'Course 32'], ['/student/login?next=//evil.test', 'Student home']])('resumes signed-in student from %s', async (route, text) => {
    stubFetch(path => path === '/student/me' ? { status: 200, body: { student: { student_id: 'me', wcode: 'W123456' }, classes: [] } } : problem(401, 'no staff'))
    renderRouted(route)
    expect(await screen.findByText(text!)).toBeVisible()
  })
  it('accepts six digits and returns to the course after a failed attempt without leaking which credential was wrong', async () => {
    let count = 0
    const { calls } = stubFetch(path => path === '/student/login' && ++count > 1 ? { status: 200, body: {} } : problem(401, 'private'))
    renderRouted('/student/login?next=courses/32')
    fireEvent.change(await screen.findByLabelText('Student number'), { target: { value: '000012' } })
    fireEvent.change(screen.getByLabelText('Phone number'), { target: { value: '089-123-4567' } })
    fireEvent.click(screen.getByText('Sign in'))
    expect(await screen.findByRole('alert')).toHaveTextContent('Student number or phone does not match')
    expect(calls.find(c => c.method === 'POST')?.body).toEqual({ wcode: 'W000012', phone: '0891234567' })
    fireEvent.click(screen.getByText('Sign in'))
    expect(await screen.findByText('Course 32')).toBeVisible()
  })

  it('opens exactly the chosen reward after sign-in without replaying a spend', async () => {
    const student = { student_id: 's1', wcode: 'W000011', full_name: 'Pim', balance: 200 }
    const { calls } = stubFetch(path => {
      if (path === '/student/login') return { status: 200, body: student }
      if (path === '/student/bag') return { status: 200, body: { student, bag: [] } }
      if (path === '/student/rewards') return { status: 200, body: { balance: 200, rewards: [
        { reward_id: 1, name: 'Mug', points: 50 }, { reward_id: 2, name: 'Bag tag', points: 150 },
      ] } }
      return problem(401, 'no session')
    })
    renderRouted('/student/login?next=rewards&reward=2')
    fireEvent.change(await screen.findByLabelText('Student number'), { target: { value: 'W000011' } })
    fireEvent.change(screen.getByLabelText('Phone number'), { target: { value: '0891234567' } })
    fireEvent.click(screen.getByText('Sign in'))
    const dialog = await screen.findByRole('dialog', { name: 'Bag tag' })
    expect(dialog).toHaveTextContent('W000011')
    expect(dialog).toHaveTextContent('Redeem now')
    expect(calls.filter(c => c.method === 'POST').map(c => c.path)).toEqual(['/student/login'])
  })
  it.each([[429, 'RATE_LIMITED', /Too many attempts/], [403, 'ACCOUNT_EXPIRED', /expired/], [403, 'STUDENT_TERMINATED', /closed/], [503, 'INTERNAL', /connection/]] as const)('distinguishes sign-in problem %s %s', async (status, code, copy) => {
    stubFetch(path => path === '/student/login' ? problem(status, 'private', code) : problem(401, 'no session'))
    renderRouted('/student/login')
    fireEvent.change(await screen.findByLabelText('Student number'), { target: { value: '000011' } })
    fireEvent.change(screen.getByLabelText('Phone number'), { target: { value: '0891234567' } })
    fireEvent.click(screen.getByText('Sign in'))
    expect(await screen.findByRole('alert')).toHaveTextContent(copy)
  })
  it('opens the in-app scanner from the sign-in page', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/auth/me') return problem(401, 'unauthenticated');
      return problem(401, 'no session');
    });
    renderRoot();
    const scan = await screen.findByRole('button', { name: 'Check in without a phone number' });
    scan.focus();
    fireEvent.click(scan);
    // jsdom has no camera: the same honest fallback as every other scan.
    expect(await screen.findByText(/Can't open the camera/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    await waitFor(() => expect(scan).toHaveFocus());
  });

  it('shows the student door while the staff session check is pending', async () => {
    let release!: (v: { status: number; body: unknown }) => void;
    const gate = new Promise<{ status: number; body: unknown }>((res) => {
      release = res;
    });
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/auth/me') return gate;
      return problem(401, 'no session');
    });
    renderRouted();
    expect(await screen.findByLabelText('Student number')).toBeVisible();
    expect(screen.queryByText('Courses home')).not.toBeInTheDocument();
    release(problem(401, 'unauthenticated'));
    expect(screen.getByLabelText('Student number')).toBeVisible();
  });

  it('navigates signed-in staff to courses once me resolves', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/auth/me')
        return {
          status: 200,
          body: {
            user_id: 'u1',
            email: 'teacher@example.com',
            full_name: 'Teacher',
            role: 'teacher',
            csrf_token: '',
            permissions: [],
          },
        };
      return problem(404, 'not stubbed');
    });
    renderRouted();
    expect(await screen.findByText('Courses home')).toBeInTheDocument();
    expect(screen.queryByLabelText('Student number')).not.toBeInTheDocument();
  });
});

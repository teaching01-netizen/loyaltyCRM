import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { LandingRoute } from './landing'

function renderLanding() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <LandingRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

function renderLandingRouted() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/']}>
        <Routes>
          <Route path="/" element={<LandingRoute />} />
          <Route path="/courses" element={<p>Courses home</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('LandingRoute', () => {
  it('opens the in-app scanner from the front door', async () => {
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/auth/me') return problem(401, 'unauthenticated');
      return problem(404, 'not stubbed');
    });
    renderLanding();
    fireEvent.click(await screen.findByRole('button', { name: 'Scan a QR code' }));
    // jsdom has no camera: the same honest fallback as every other scan.
    expect(await screen.findByText(/Can't open the camera/)).toBeInTheDocument();
  });

  it('renders no hero or scan affordance while me is pending', async () => {
    let release!: (v: { status: number; body: unknown }) => void;
    const gate = new Promise<{ status: number; body: unknown }>((res) => {
      release = res;
    });
    stubFetch((path, method) => {
      if (method === 'GET' && path === '/auth/me') return gate;
      return problem(404, 'not stubbed');
    });
    renderLandingRouted();
    expect(screen.queryByText("Check in to today's class")).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Scan a QR code' })).not.toBeInTheDocument();
    expect(screen.queryByText('Courses home')).not.toBeInTheDocument();
    release(problem(401, 'unauthenticated'));
    // Once me settles as signed-out, today's landing is unchanged.
    expect(await screen.findByRole('button', { name: 'Scan a QR code' })).toBeInTheDocument();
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
    renderLandingRouted();
    expect(await screen.findByText('Courses home')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Scan a QR code' })).not.toBeInTheDocument();
  });
});

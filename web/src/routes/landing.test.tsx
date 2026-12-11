import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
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
});

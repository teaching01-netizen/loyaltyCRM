import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import type { Me } from '../shared/api/types'
import { AppShell } from './shell'

const fullMe: Me = {
  user_id: 'u1',
  email: 'teacher@example.com',
  full_name: 'Test Teacher',
  role: 'admin',
  csrf_token: 'csrf',
  permissions: [
    'home',
    'class_attendance',
    'course',
    'campaign',
    'student',
    'reward',
    'redemption',
    'point',
    'role_permission',
    'administrator',
  ],
}

type MeResponse = { status: number; body: unknown }

function renderShell(initialPath: string, meResponse: () => MeResponse) {
  stubFetch((path, method) => {
    if (method === 'GET' && path === '/auth/me') return meResponse()
    if (method === 'POST' && path === '/auth/logout') return { status: 200, body: {} }
    return problem(404, 'not stubbed')
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createMemoryRouter(
    [
      { path: '/login', element: <h1>Staff login</h1> },
      {
        element: <AppShell />,
        children: [
          { path: 'courses', element: <h1>Courses page</h1> },
          { path: 'courses/:courseId', element: <h1>Course detail</h1> },
          { path: 'rewards', element: <h1>Rewards page</h1> },
          { path: 'rewards/redemptions', element: <h1>Redemptions page</h1> },
          { path: 'account', element: <h1>Sessions page</h1> },
        ],
      },
    ],
    { initialEntries: [initialPath] },
  )
  const utils = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return { router, ...utils }
}

const okMe = (): MeResponse => ({ status: 200, body: fullMe })

describe('AppShell mobile navigation', () => {
  it('menu reaches every rail destination plus Sessions and Sign out, with one /courses entry', async () => {
    renderShell('/courses', okMe)
    await screen.findByRole('heading', { name: 'Courses page' })

    const menuButton = screen.getByRole('button', { name: /menu/i })
    expect(menuButton).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(menuButton)
    expect(menuButton).toHaveAttribute('aria-expanded', 'true')

    const mobileHeader = menuButton.closest('header')
    expect(mobileHeader).not.toBeNull()
    const withinMobile = within(mobileHeader as HTMLElement)
    const expected: Array<[string, string]> = [
      ['Courses', '/admin/courses'],
      ['Campaigns', '/admin/campaigns'],
      ['Students', '/admin/students'],
      ['Rewards', '/rewards'],
      ['Redemptions', '/rewards/redemptions'],
      ['Movement', '/points'],
      ['Migration & sync', '/admin/migration'],
      ['Roles', '/admin/roles'],
      ['Audit', '/admin/audit'],
      ['Staff', '/admin/staff'],
      ['Sessions', '/account'],
    ]
    for (const [name, href] of expected) {
      expect(withinMobile.getByRole('link', { name }), name).toHaveAttribute('href', href)
    }
    expect(withinMobile.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
    expect(mobileHeader?.querySelectorAll('a[href="/courses"]')).toHaveLength(1)
  })
})

describe('AppShell session errors', () => {
  it('redirects to login only on a 401', async () => {
    const { router } = renderShell('/courses', () => problem(401, 'unauthenticated', 'UNAUTHENTICATED'))
    await screen.findByRole('heading', { name: 'Staff login' })
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
  })

  it('keeps the shell on a 500, shows the retry gate, and recovers on refetch', async () => {
    let fail = true
    const { router, container } = renderShell('/courses', () =>
      fail ? problem(500, 'Session service down', 'INTERNAL') : okMe(),
    )
    await screen.findByText('Session service down')
    expect(router.state.location.pathname).toBe('/courses')
    expect(screen.queryByRole('heading', { name: 'Courses page' })).toBeNull()
    expect(container.querySelector('aside')).not.toBeNull()

    fail = false
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await screen.findByRole('heading', { name: 'Courses page' })
  })
})

describe('AppShell rail active states', () => {
  it('lights Class Attendance on a course detail route', async () => {
    const { container } = renderShell('/courses/42', okMe)
    await screen.findByRole('heading', { name: 'Course detail' })
    const rail = container.querySelector('aside') as HTMLElement
    expect(within(rail).getByRole('link', { name: 'Class Attendance' })).toHaveAttribute('aria-current', 'page')
  })

  it('lights Rewards only on the catalogue, not on the redemptions route', async () => {
    const catalogue = renderShell('/rewards', okMe)
    await screen.findByRole('heading', { name: 'Rewards page' })
    const catalogueRail = catalogue.container.querySelector('aside') as HTMLElement
    expect(within(catalogueRail).getByRole('link', { name: 'Rewards' })).toHaveAttribute('aria-current', 'page')
    catalogue.unmount()

    const { container } = renderShell('/rewards/redemptions', okMe)
    await screen.findByRole('heading', { name: 'Redemptions page' })
    const rail = container.querySelector('aside') as HTMLElement
    expect(within(rail).getByRole('link', { name: 'Redemptions' })).toHaveAttribute('aria-current', 'page')
    expect(within(rail).getByRole('link', { name: 'Rewards' })).not.toHaveAttribute('aria-current')
  })
})

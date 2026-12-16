import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { problem, stubFetch } from '../test/fetch-stub'
import { meQuery } from '../shared/api/ops/session'
import type { Me } from '../shared/api/types'
import { ChangePasswordRoute } from './change-password'

const mustChangeMe: Me = {
  user_id: 'u1',
  email: 'ada@example.com',
  full_name: 'Ada Admin',
  role: 'Administrator',
  csrf_token: 'token',
  permissions: ['administrator'],
  must_change_password: true,
}

function Destination() {
  const location = useLocation()
  return <h1>At {location.pathname}</h1>
}

function renderChange(url = '/account/password?next=%2Fcourses') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(meQuery.queryKey, mustChangeMe)
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/account/password" element={<ChangePasswordRoute />} />
          <Route path="/courses" element={<Destination />} />
          <Route path="/account" element={<Destination />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { client }
}

function fillForm(current: string, next: string, confirm = next) {
  fireEvent.change(screen.getByLabelText('Current password'), { target: { value: current } })
  fireEvent.change(screen.getByLabelText('New password'), { target: { value: next } })
  fireEvent.change(screen.getByLabelText('New password again'), { target: { value: confirm } })
}

describe('ChangePasswordRoute', () => {
  // Regression: onSuccess awaited a fresh /auth/me before navigating. When
  // that read failed after the password change had already succeeded, the
  // mutation fell into its error state, the form cleared, and the cached
  // session still forced the must-change redirect back onto this page.
  it('navigates to next after a successful change even when the session read fails', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'POST' && path === '/auth/password/change') return { status: 204, body: undefined }
      if (method === 'GET' && path === '/auth/me') return problem(500, 'session read is down', 'INTERNAL')
      return problem(404, 'not stubbed')
    })
    const { client } = renderChange()
    fillForm('temporary-pass-1', 'a-long-new-passphrase')
    fireEvent.click(screen.getByRole('button', { name: /Change password/ }))

    expect(await screen.findByRole('heading', { name: 'At /courses' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(calls.find((c) => c.path === '/auth/password/change')?.body).toEqual({
      current_password: 'temporary-pass-1',
      new_password: 'a-long-new-passphrase',
    })
    expect(client.getQueryData<Me>(meQuery.queryKey)?.must_change_password).toBe(false)
  })

  it('keeps the form and flags a mismatch when the two new passwords differ', async () => {
    const { calls } = stubFetch(() => problem(500, 'should not be called', 'INTERNAL'))
    renderChange()
    fillForm('temporary-pass-1', 'a-long-new-passphrase', 'a-different-passphrase')
    fireEvent.click(screen.getByRole('button', { name: /Change password/ }))
    expect(await screen.findByText('The two new passwords do not match.')).toBeInTheDocument()
    expect(calls).toEqual([])
    expect(screen.getByRole('heading', { name: 'Choose a new password' })).toBeInTheDocument()
  })
})

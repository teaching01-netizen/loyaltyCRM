import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { AbsencesRoute } from './absences'

const REPORT = {
  session_id: 7,
  enrolled: 2,
  checked_in: 1,
  attendance_rate: 0.5,
  absent: [
    { student_id: 'stu-1', wcode: 'W000001', full_name: 'Ada Srisai' },
    { student_id: 'stu-2', wcode: 'W000002', full_name: 'Ben Boon', note: 'Called in sick', note_by: 'Pi Biebie' },
  ],
}

function renderAbsences(entry = '/rooms/7/absences') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[entry]}>
        <Routes>
          <Route path="/rooms/:sessionId/absences" element={<AbsencesRoute />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubReport(opts: { save?: () => Promise<{ status: number; body: unknown }> } = {}) {
  return stubFetch((path, method) => {
    if (method === 'GET' && path === '/sessions/7/absences') {
      return { status: 200, body: REPORT }
    }
    if (method === 'PUT' && path === '/sessions/7/absences/stu-1') {
      return opts.save ? opts.save() : { status: 200, body: {} }
    }
    return problem(404, 'not stubbed')
  })
}

function saveCalls(calls: { path: string; method: string; body: unknown }[]) {
  return calls.filter((c) => c.method === 'PUT')
}

describe('Absences note dialog', () => {
  it('opens at the trigger with the textarea focused, helper text and a gated Save', async () => {
    stubReport()
    renderAbsences()

    fireEvent.click(await screen.findByRole('button', { name: 'Add note' }))

    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('Ada Srisai')
    expect(dialog).toHaveTextContent('An absence note is an annotation, not a check-in.')
    const textarea = within(dialog).getByLabelText('Note')
    expect(textarea).toHaveFocus()
    expect(dialog).toHaveTextContent('At least 2 characters.')
    // Empty note: Save stays disabled under the 2-character floor.
    expect(within(dialog).getByText('Save note').closest('button')).toBeDisabled()
  })

  it('Esc closes the dialog and sends nothing; Cancel does the same on reopen', async () => {
    const { calls } = stubReport()
    renderAbsences()

    fireEvent.click(await screen.findByRole('button', { name: 'Add note' }))
    await screen.findByRole('dialog')
    fireEvent.keyDown(document, { key: 'Escape', code: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(saveCalls(calls)).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: 'Add note' }))
    const reopened = await screen.findByRole('dialog')
    fireEvent.click(within(reopened).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(saveCalls(calls)).toHaveLength(0)
    // The row is untouched: still offering Add note.
    expect(screen.getByRole('button', { name: 'Add note' })).toBeInTheDocument()
  })

  it('save sends the same PUT payload and closes on success', async () => {
    const { calls } = stubReport()
    renderAbsences()

    fireEvent.click(await screen.findByRole('button', { name: 'Add note' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Note'), { target: { value: 'Called in sick' } })
    fireEvent.click(within(dialog).getByText('Save note').closest('button') as HTMLElement)

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(saveCalls(calls)).toHaveLength(1)
    expect(saveCalls(calls)[0]?.path).toBe('/sessions/7/absences/stu-1')
    expect(saveCalls(calls)[0]?.body).toEqual({ note: 'Called in sick' })
  })

  it('close is gated while the save is pending: Cancel disabled and Esc inert', async () => {
    let release: (() => void) | undefined
    const { calls } = stubReport({
      save: () =>
        new Promise<{ status: number; body: unknown }>((resolve) => {
          release = () => resolve({ status: 200, body: {} })
        }),
    })
    renderAbsences()

    fireEvent.click(await screen.findByRole('button', { name: 'Add note' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Note'), { target: { value: 'Called in sick' } })
    fireEvent.click(within(dialog).getByText('Save note').closest('button') as HTMLElement)

    expect(await screen.findByText('Saving')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled()
    fireEvent.keyDown(document, { key: 'Escape', code: 'Escape' })
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(saveCalls(calls)).toHaveLength(1)

    release?.()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('an invalid session address gets a BackLink to courses', async () => {
    stubReport()
    renderAbsences('/rooms/abc/absences')

    expect(await screen.findByText('That class address is not valid.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Back to courses/ })).toHaveAttribute('href', '/courses')
  })
})

it('hides ledger actions for attendance-only staff', async () => {
  stubFetch(path=>({status:200,body:path==='/auth/me'?{permissions:['class_attendance']}:REPORT}))
  renderAbsences()
  expect(await screen.findByText('Ada Srisai')).toBeVisible()
  expect(screen.queryByText('Ledger')).toBeNull()
})

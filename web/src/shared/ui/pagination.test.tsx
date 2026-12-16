import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { LocalList, Pagination } from './pagination'

it('keeps first, current and last pages reachable and clamps a removed last page', () => {
  const onPage = vi.fn()
  const { rerender } = render(<Pagination page={50} total={1000} onPage={onPage} />)
  expect(screen.getByRole('button', { name: 'Page 50' })).toHaveAttribute('aria-current', 'page')
  expect(screen.getAllByText('…')).toHaveLength(2)
  fireEvent.click(screen.getByRole('button', { name: 'Page 100' }))
  expect(onPage).toHaveBeenCalledWith(100)
  rerender(<Pagination page={100} total={990} onPage={onPage} />)
  expect(onPage).toHaveBeenLastCalledWith(99)
})

it('filters the full local list before paging and clears back to page one', async () => {
  const rows = Array.from({ length: 12 }, (_, i) => 'Student ' + (i + 1))
  render(<LocalList rows={rows} label="Search students" placeholder="Name" text={name => name}>
    {visible => <ul>{visible.map(name => <li key={name}>{name}</li>)}</ul>}
  </LocalList>)
  fireEvent.click(screen.getByText('Next'))
  expect(screen.getByText('Showing 11–12 of 12')).toBeVisible()
  fireEvent.change(screen.getByRole('searchbox'), {target: {value: 'STUDENT 2'}})
  expect(await screen.findByText('Student 2')).toBeVisible()
  expect(screen.queryByText('Next')).toBeNull()
  fireEvent.click(screen.getByRole('button', {name: 'Clear search'}))
  expect(await screen.findByText('Showing 1–10 of 12')).toBeVisible()
})

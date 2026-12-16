import { useEffect, useState, type ReactNode } from 'react'
import { SearchField } from './form'
import { useFilter } from '../use-filter'

export const pageSize = 10

export function usePage(name = 'page') {
  const [raw, setPage] = useFilter(name)
  const page = /^[1-9]\d{0,8}$/.test(raw) ? Number(raw) : 1
  return { page, onPage: (next: number) => setPage(next === 1 ? '' : String(next)) }
}

type Props = {
  page: number
  total?: number
  onPage: (page: number) => void
  disabled?: boolean
}

export function Pagination({ page, total, onPage, disabled }: Props) {
  const last = Math.max(1, Math.ceil((total ?? 0) / pageSize))
  useEffect(() => {
    if (!disabled && total !== undefined && page > last) onPage(last)
  }, [disabled, page, last, total, onPage])
  if (!total || page > last) return null

  const numbers = last <= 7
    ? Array.from({ length: last }, (_, i) => i + 1)
    : [1, ...Array.from({ length: 3 }, (_, i) => Math.min(last - 3, Math.max(2, page - 1)) + i), last]
  const button = 'min-h-10 min-w-10 rounded-md px-2 hover:bg-subtle disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 aria-[current=page]:bg-ink aria-[current=page]:text-white'
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 py-4 text-sub">
      <span aria-live="polite" className="num text-secondary">
        Showing {(page - 1) * pageSize + 1}–{Math.min(page * pageSize, total)} of {total}
      </span>
      {last > 1 && <nav aria-label="Pagination" className="flex flex-wrap items-center gap-1">
        <button type="button" className={button} disabled={disabled || page === 1} onClick={() => onPage(page - 1)}>Previous</button>
        {numbers.map((n, i) => (
          <span key={n}>
            {n > (numbers[i - 1] ?? 0) + 1 && <span aria-hidden="true" className="px-1">…</span>}
            <button type="button" className={button} disabled={disabled} aria-label={`Page ${n}`}
              aria-current={page === n ? 'page' : undefined} onClick={() => n !== page && onPage(n)}>{n}</button>
          </span>
        ))}
        <button type="button" className={button} disabled={disabled || page === last} onClick={() => onPage(page + 1)}>Next</button>
      </nav>}
    </div>
  )
}

export function pageRows<T>(rows: T[], page: number) {
  return rows.slice((page - 1) * pageSize, page * pageSize)
}

// For complete lists already loaded with a detail screen.
export function LocalList<T>({ rows, label, placeholder, text, children, initialPage = 1 }: {
  rows: T[]
  label: string
  placeholder: string
  text: (row: T) => string
  children: (rows: T[]) => ReactNode
  initialPage?: number
}) {
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(initialPage)
  const term = query.trim().toLowerCase()
  const matches = term ? rows.filter(row => text(row).toLowerCase().includes(term)) : rows
  if (!rows.length) return children([])
  return <>
    <div className="mt-4 max-w-search">
      <SearchField label={label} placeholder={placeholder} value={query}
        onQueryChange={value => { setQuery(value); setPage(1) }} />
    </div>
    {matches.length ? children(pageRows(matches, page)) : <p role="status" className="py-4">No matching records.</p>}
    <Pagination page={page} onPage={setPage} total={matches.length} />
  </>
}

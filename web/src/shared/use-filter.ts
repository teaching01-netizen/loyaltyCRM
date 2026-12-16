import { useLocation, useNavigate } from 'react-router-dom'

function valid(name: string, value: string) {
  if (name === 'month') return /^\d{4}-(0[1-9]|1[0-2])$/.test(value)
  if (name === 'from' || name === 'to') {
    const date = new Date(value)
    return /^\d{4}-\d{2}-\d{2}$/.test(value) && Number.isFinite(+date) && date.toISOString().startsWith(value)
  }
  if (['campaignID', 'courseID', 'rewardId'].includes(name))
    return /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value))
  return true
}

export function useFilter<T extends string = string>(name: string, fallback: T = '' as T, choices?: readonly T[]) {
  const location = useLocation()
  const navigate = useNavigate()
  const raw = new URLSearchParams(location.search).get(name) as T | null
  const value = raw !== null && valid(name, raw) && (!choices || choices.includes(raw)) ? raw : fallback
  function update(next: T, clear: string[] = []) {
    const params = new URLSearchParams(location.search)
    for (const key of clear) params.delete(key)
    if (next === fallback) params.delete(name)
    else params.set(name, next)
    navigate({search: params.toString(), hash: name === 'month' ? '' : location.hash}, {replace: ['search', 'query', 'q', 'balanceQuery'].includes(name), preventScrollReset: true, state: location.state})
  }
  return [value, update] as const
}

// Carry list context in history, without putting it in a student's URL.
export function useListContext() {
  const {pathname, search, hash, state} = useLocation()
  const previous = state?.staffList
  const source = typeof previous === 'string' && /^\/(points|admin\/students|admin\/courses(?:\/\d+\/enrol)?|courses|rooms\/\d+(?:\/absences)?)(?:[?#]|$)/.test(previous)
    ? previous : undefined
  return { source, linkState: {staffList: pathname + search + hash} }
}

export function useCursorPages(name: string) {
  const [history, update] = useFilter(name)
  const pages = history.split(',').map(Number)
  const cursors = pages.every(n => Number.isSafeInteger(n) && n > 0) ? pages : []
  return {
    after: cursors.at(-1),
    newer: () => update(cursors.slice(0, -1).join(',')),
    older: (id: number) => update([...cursors, id].join(',')),
  }
}

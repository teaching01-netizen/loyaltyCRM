import { useEffect } from 'react'
import { useMatches } from 'react-router-dom'

// The route table declares each page's name in `handle.title`. Updating
// document.title on every route change tells screen readers the new page
// name and makes browser tabs and history entries distinguishable
// (WCAG 2.4.2). A route without a title keeps the app name.
export function DocumentTitle() {
  const matches = useMatches()
  let page = ''
  for (let i = matches.length - 1; i >= 0; i -= 1) {
    const handle = matches[i]?.handle as { title?: unknown } | undefined
    if (typeof handle?.title === 'string') {
      page = handle.title
      break
    }
  }
  useEffect(() => {
    document.title = page ? `${page} · Check-in` : 'Check-in'
  }, [page])
  return null
}

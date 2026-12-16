import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ChevronLeft, Download } from './icons'

// Tier N navigation links (docs/design/09): tealdeep + underlined, so
// the affordance is shape-and-colour, never colour alone and never
// hover-dependent. Standalone links only — row actions are bordered
// Buttons (button.tsx), list rows navigate via chevron disclosure.
export const textLinkClass =
  'inline-flex min-h-11 items-center gap-1.5 text-sub font-medium text-tealdeep underline underline-offset-4 decoration-tealdeep/40 transition-[opacity,transform] duration-140 hover:decoration-tealdeep'

export function TextLink({
  state,
  to,
  href,
  className = '',
  children,
}: {
  state?: unknown
  to?: string
  href?: string
  className?: string
  children: ReactNode
}) {
  const cls = [textLinkClass, className].join(' ')
  if (to) {
    return (
      <Link to={to} state={state} className={cls}>
        {children}
      </Link>
    )
  }
  return (
    <a href={href} className={cls}>
      {children}
    </a>
  )
}

// BackLink is how a detail page says "you came from X": chevron +
// underlined destination-named label, never a bare word.
export function BackLink({
  to,
  className = '',
  children,
}: {
  to: string
  className?: string
  children: ReactNode
}) {
  return (
    <Link to={to} className={[textLinkClass, className].join(' ')}>
      <ChevronLeft />
      {children}
    </Link>
  )
}

// ExportLink is the one export/download treatment: a bordered
// secondary button with a Download icon (the TemplateLink look,
// generalised). Same job, same style, every surface.
//
// S17: the click fetches the href instead of navigating. A refused export
// (a problem response) used to replace the whole page with raw JSON; now
// the server's detail lands inline beside the link and the person stays
// where they were. On success the body downloads as a blob (filename from
// Content-Disposition, else the URL basename). The anchor itself is kept —
// same href, same accessible name — so an unavailable-JS or middle-click
// visit still reaches the endpoint, and GET needs no CSRF header: client.ts
// only adds one to unsafe methods, and credentials ride along same-origin.
export function ExportLink({
  href,
  className = '',
  children,
}: {
  href: string
  className?: string
  children: ReactNode
}) {
  const [error, setError] = useState<string | null>(null)

  async function download(event: React.MouseEvent<HTMLAnchorElement>) {
    event.preventDefault()
    setError(null)
    let response: Response
    try {
      response = await fetch(href, { credentials: 'same-origin' })
    } catch {
      setError('That export could not be downloaded. Try again.')
      return
    }
    if (!response.ok) {
      setError(await problemDetailOf(response))
      return
    }
    try {
      const blob = await response.blob()
      const anchor = document.createElement('a')
      anchor.download = filenameOf(response, href)
      if (typeof URL.createObjectURL === 'function') {
        const url = URL.createObjectURL(blob)
        anchor.href = url
        document.body.appendChild(anchor)
        anchor.click()
        anchor.remove()
        if (typeof URL.revokeObjectURL === 'function') {
          URL.revokeObjectURL(url)
        }
      } else {
        // No blob URLs in this environment (older webviews, jsdom): fall
        // back to a direct download anchor against the same href.
        anchor.href = href
        document.body.appendChild(anchor)
        anchor.click()
        anchor.remove()
      }
    } catch {
      setError('That export could not be downloaded. Try again.')
    }
  }

  return (
    <>
      <a
        href={href}
        onClick={(event) => void download(event)}
        className={[
          'inline-flex h-11 md:h-9 items-center justify-center gap-2 rounded-md border border-line bg-surface px-4 text-sub font-medium text-ink transition-[color,background-color,border-color,opacity,transform] duration-140 hover:border-muted',
          className,
        ].join(' ')}
      >
        <Download />
        {children}
      </a>
      {error ? (
        <span role="alert" className="ml-2 text-sub text-red">
          {error}
        </span>
      ) : null}
    </>
  )
}

async function problemDetailOf(response: Response): Promise<string> {
  try {
    const body = (await response.json()) as { detail?: unknown }
    if (typeof body.detail === 'string' && body.detail) {
      return body.detail
    }
  } catch {
    // A non-JSON refusal keeps the generic sentence below.
  }
  return 'That export could not be downloaded. Try again.'
}

function filenameOf(response: Response, href: string): string {
  const disposition = response.headers?.get?.('Content-Disposition') ?? ''
  const match = disposition.match(/filename\*=(?:UTF-8''|")?([^";]+)"?/i)
  const named = match?.[1]?.trim()
  if (named) {
    try {
      return decodeURIComponent(named.replace(/"$/, ''))
    } catch {
      return named.replace(/"$/, '')
    }
  }
  const path = href.split('?')[0]?.split('#')[0] ?? ''
  const base = path.split('/').filter(Boolean).pop() ?? ''
  if (base) {
    try {
      return decodeURIComponent(base)
    } catch {
      return base
    }
  }
  return 'download'
}

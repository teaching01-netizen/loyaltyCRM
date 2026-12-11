import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ChevronLeft, Download } from './icons'

// Tier N navigation links (docs/design/09): tealdeep + underlined, so
// the affordance is shape-and-colour, never colour alone and never
// hover-dependent. Standalone links only — row actions are bordered
// Buttons (button.tsx), list rows navigate via chevron disclosure.
export const textLinkClass =
  'inline-flex min-h-11 items-center gap-1.5 text-sub font-medium text-tealdeep underline underline-offset-4 decoration-tealdeep/40 transition-[opacity,transform] duration-140 hover:decoration-tealdeep'

export function TextLink({
  to,
  href,
  className = '',
  children,
}: {
  to?: string
  href?: string
  className?: string
  children: ReactNode
}) {
  const cls = [textLinkClass, className].join(' ')
  if (to) {
    return (
      <Link to={to} className={cls}>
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
export function ExportLink({
  href,
  className = '',
  children,
}: {
  href: string
  className?: string
  children: ReactNode
}) {
  return (
    <a
      href={href}
      className={[
        'inline-flex h-11 md:h-9 items-center justify-center gap-2 rounded-md border border-line bg-surface px-4 text-sub font-medium text-ink transition-[color,background-color,border-color,opacity,transform] duration-140 hover:border-muted',
        className,
      ].join(' ')}
    >
      <Download />
      {children}
    </a>
  )
}

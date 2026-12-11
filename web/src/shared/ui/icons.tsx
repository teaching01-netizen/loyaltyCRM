// Inline 16px stroke icons in the rail's icon language (stroke 1.8,
// currentColor). Every icon is aria-hidden by construction: the
// meaning always lives in adjacent text or an aria-label, so a glyph
// can never become the only cue (docs/design/09).

export function ChevronLeft({ className = 'h-4 w-4 shrink-0' }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
      <path d="M10.5 3L5.5 8l5 5" />
    </svg>
  )
}

export function ChevronRight({ className = 'h-4 w-4 shrink-0' }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
      <path d="M5.5 3l5 5-5 5" />
    </svg>
  )
}

export function Download({ className = 'h-4 w-4 shrink-0' }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
      <path d="M8 2v8M5 7l3 3 3-3M2.5 13.5h11" />
    </svg>
  )
}

export function Search({ className = 'h-4 w-4 shrink-0' }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
      <circle cx="7" cy="7" r="4.5" />
      <path d="M10.2 10.2L14 14" />
    </svg>
  )
}

export function Xmark({ className = 'h-4 w-4 shrink-0' }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
      <path d="M4 4l8 8M12 4l-8 8" />
    </svg>
  )
}

import { sanitizeHtml } from './sanitize'

// Render-side rich text: the stored string is raw admin HTML, so it is
// sanitized here before it ever reaches dangerouslySetInnerHTML. Empty or
// whitespace-only descriptions render nothing.
export function RichTextView({ html, className }: { html: string; className?: string }) {
  if (!html || !html.trim()) {
    return null
  }
  return (
    <div
      className={['[&_iframe]:max-w-full [&_img]:max-w-full', className].filter(Boolean).join(' ')}
      dangerouslySetInnerHTML={{ __html: sanitizeHtml(html) }}
    />
  )
}

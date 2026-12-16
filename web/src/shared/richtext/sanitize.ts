// Render-side sanitizer for admin-authored reward descriptions. The server
// stores the editor's raw HTML string as-is; this module is the only thing
// standing between that string and a student's browser, so when in doubt
// it strips: unknown tags are unwrapped, dangerous subtrees dropped, and
// every attribute not on the per-tag allowlist is removed.

const ALLOWED_TAGS = new Set([
  'p', 'br', 'div', 'span', 'font', 'b', 'strong', 'i', 'em', 'u', 's',
  'ul', 'ol', 'li', 'a', 'img', 'iframe',
])

// Elements dropped together with everything inside them: active content,
// embedding, forms, and document plumbing a description never needs.
const DROP_TAGS = new Set([
  'script', 'style', 'object', 'embed', 'form', 'frame', 'frameset',
  'base', 'link', 'meta', 'title', 'template', 'noscript', 'svg', 'math',
])

const ALLOWED_ATTRS: Record<string, string[]> = {
  a: ['href'],
  img: ['src', 'alt', 'title'],
  iframe: ['src', 'width', 'height', 'allowfullscreen'],
  font: ['color'],
}

export function sanitizeHtml(html: string): string {
  if (!html) {
    return ''
  }
  const doc = new DOMParser().parseFromString(html, 'text/html')
  sanitizeChildren(doc.body)
  return doc.body.innerHTML
}

function sanitizeChildren(parent: Node): void {
  for (const child of Array.from(parent.childNodes)) {
    if (child.nodeType === 3) {
      continue // text nodes serialize inertly (escaped)
    }
    if (child.nodeType !== 1) {
      child.remove() // comments and other non-element nodes
      continue
    }
    const el = child as Element
    const tag = el.tagName.toLowerCase()
    if (DROP_TAGS.has(tag)) {
      el.remove()
      continue
    }
    if (!ALLOWED_TAGS.has(tag)) {
      sanitizeChildren(el)
      unwrap(el)
      continue
    }
    sanitizeChildren(el)
    if (!cleanAttributes(el, tag)) {
      el.remove()
    }
  }
}

function unwrap(el: Element): void {
  const parent = el.parentNode
  if (!parent) {
    return
  }
  while (el.firstChild) {
    parent.insertBefore(el.firstChild, el)
  }
  el.remove()
}

// Strips every attribute except the tag's allowlist (each kept value is
// re-validated). Returns false when the element itself must go: an iframe
// without an allowlisted embed src, or an img without a safe src.
function cleanAttributes(el: Element, tag: string): boolean {
  const allowed = ALLOWED_ATTRS[tag] ?? []
  const kept = new Map<string, string>()
  for (const attr of allowed) {
    if (!el.hasAttribute(attr)) {
      continue
    }
    const value = el.getAttribute(attr) ?? ''
    if (isValidAttr(tag, attr, value)) {
      kept.set(attr, attr === 'allowfullscreen' ? '' : value)
    }
  }
  for (const attr of Array.from(el.attributes)) {
    el.removeAttribute(attr.name)
  }
  for (const [name, value] of kept) {
    el.setAttribute(name, value)
  }
  if (tag === 'iframe') {
    return kept.has('src')
  }
  if (tag === 'img') {
    return kept.has('src')
  }
  return true
}

function isValidAttr(tag: string, attr: string, value: string): boolean {
  if (tag === 'a' && attr === 'href') {
    return isAllowedLink(value)
  }
  if (tag === 'img' && attr === 'src') {
    return isAllowedImageSrc(value)
  }
  if (tag === 'img') {
    return true // alt/title are inert text once serialized as attributes
  }
  if (tag === 'iframe') {
    if (attr === 'src') {
      return isAllowedIframeSrc(value)
    }
    if (attr === 'width' || attr === 'height') {
      return /^\d+$/.test(value.trim())
    }
    return attr === 'allowfullscreen'
  }
  if (tag === 'font' && attr === 'color') {
    return isValidFontColor(value)
  }
  return false
}

function parseUrl(value: string): URL | null {
  try {
    return new URL(value.trim())
  } catch {
    return null
  }
}

function isAllowedLink(value: string): boolean {
  const url = parseUrl(value)
  return !!url && (url.protocol === 'http:' || url.protocol === 'https:' || url.protocol === 'mailto:')
}

function isAllowedImageSrc(value: string): boolean {
  // Raster subtypes only (SEC-006): data:image/svg+xml is refused here
  // as it is by the server-side sanitizer.
  if (/^data:image\/(png|jpeg|gif|webp);/i.test(value.trim())) {
    return true
  }
  const url = parseUrl(value)
  return !!url && (url.protocol === 'http:' || url.protocol === 'https:')
}

function isAllowedIframeSrc(value: string): boolean {
  const url = parseUrl(value)
  if (!url || url.protocol !== 'https:') {
    return false
  }
  if (url.hostname === 'www.youtube-nocookie.com') {
    return /^\/embed\/[\w-]+\/?$/.test(url.pathname)
  }
  if (url.hostname === 'player.vimeo.com') {
    return /^\/video\/\d+\/?$/.test(url.pathname)
  }
  return false
}

function isValidFontColor(value: string): boolean {
  const v = value.trim()
  return /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/.test(v) || /^[a-zA-Z]+$/.test(v)
}

// embedVideoHtml normalizes a pasted watch/share URL to the one embed form
// the sanitizer allows; anything unrecognized returns null (no-op upstream).
export function embedVideoHtml(url: string): string | null {
  const u = parseUrl(url ?? '')
  if (!u || (u.protocol !== 'https:' && u.protocol !== 'http:')) {
    return null
  }
  const host = u.hostname.toLowerCase()
  const segments = u.pathname.split('/').filter(Boolean)
  let id: string | null = null
  let kind: 'youtube' | 'vimeo' | null = null

  if (host === 'youtu.be') {
    kind = 'youtube'
    id = segments[0] ?? null
  } else if (
    host === 'www.youtube.com' || host === 'youtube.com' || host === 'm.youtube.com' ||
    host === 'www.youtube-nocookie.com' || host === 'youtube-nocookie.com'
  ) {
    kind = 'youtube'
    if (u.pathname === '/watch') {
      id = u.searchParams.get('v')
    } else if (segments[0] === 'shorts' || segments[0] === 'embed' || segments[0] === 'live' || segments[0] === 'v') {
      id = segments[1] ?? null
    }
  } else if (host === 'vimeo.com' || host === 'www.vimeo.com') {
    kind = 'vimeo'
    id = segments[0] ?? null
  } else if (host === 'player.vimeo.com') {
    kind = 'vimeo'
    id = segments[0] === 'video' ? (segments[1] ?? null) : null
  }

  if (!id || !kind) {
    return null
  }
  if (kind === 'youtube') {
    if (!/^[\w-]+$/.test(id)) {
      return null
    }
    return '<iframe src="https://www.youtube-nocookie.com/embed/' + id + '" width="560" height="315" allowfullscreen></iframe>'
  }
  if (!/^\d+$/.test(id)) {
    return null
  }
  return '<iframe src="https://player.vimeo.com/video/' + id + '" width="560" height="315" allowfullscreen></iframe>'
}
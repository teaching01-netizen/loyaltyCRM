import { describe, expect, it } from 'vitest'
import { embedVideoHtml, sanitizeHtml } from './sanitize'

describe('sanitizeHtml', () => {
  it('removes a script element together with its content', () => {
    const out = sanitizeHtml('<p>hi</p><script>alert(1)</script><p>bye</p>')
    expect(out).not.toContain('script')
    expect(out).not.toContain('alert')
    expect(out).toContain('<p>hi</p>')
    expect(out).toContain('<p>bye</p>')
  })

  it('strips img event handlers but keeps a safe src', () => {
    const out = sanitizeHtml('<img src="https://example.com/a.png" onerror="alert(1)" alt="A cat">')
    expect(out).toContain('src="https://example.com/a.png"')
    expect(out).toContain('alt="A cat"')
    expect(out).not.toContain('onerror')
    expect(out).not.toContain('alert')
  })

  it('removes a javascript: href but keeps the link text', () => {
    const out = sanitizeHtml('<a href="javascript:alert(1)">click</a>')
    expect(out).not.toContain('javascript:')
    expect(out).not.toContain('href=')
    expect(out).toContain('>click</a>')
  })

  it('keeps an https href (and mailto, http)', () => {
    expect(sanitizeHtml('<a href="https://example.com/x">x</a>')).toContain('href="https://example.com/x"')
    expect(sanitizeHtml('<a href="http://example.com/x">x</a>')).toContain('href="http://example.com/x"')
    expect(sanitizeHtml('<a href="mailto:a@example.com">x</a>')).toContain('href="mailto:a@example.com"')
  })

  it('drops relative and protocol-relative hrefs', () => {
    expect(sanitizeHtml('<a href="/local/path">x</a>')).not.toContain('href=')
    expect(sanitizeHtml('<a href="//evil.example/x">x</a>')).not.toContain('href=')
  })

  it('removes an iframe pointing at an unknown host', () => {
    const out = sanitizeHtml('<p>a</p><iframe src="https://evil.example/embed/1"></iframe><p>b</p>')
    expect(out).not.toContain('iframe')
    expect(out).not.toContain('evil.example')
    expect(out).toContain('<p>a</p>')
  })

  it('removes a YouTube watch URL used as an iframe src (not an embed)', () => {
    const out = sanitizeHtml('<iframe src="https://www.youtube.com/watch?v=abc123"></iframe>')
    expect(out).not.toContain('iframe')
    expect(out).not.toContain('watch')
  })

  it('keeps a youtube-nocookie embed iframe with numeric dims', () => {
    const out = sanitizeHtml(
      '<iframe src="https://www.youtube-nocookie.com/embed/abc123_-X" width="560" height="315" allowfullscreen></iframe>',
    )
    expect(out).toContain('<iframe src="https://www.youtube-nocookie.com/embed/abc123_-X" width="560" height="315" allowfullscreen=""')
  })

  it('keeps a Vimeo player iframe, dropping non-numeric dimensions', () => {
    const out = sanitizeHtml('<iframe src="https://player.vimeo.com/video/12345" width="560px" height="315"></iframe>')
    expect(out).toContain('src="https://player.vimeo.com/video/12345"')
    expect(out).toContain('height="315"')
    expect(out).not.toContain('560px')
  })

  it('keeps a font color but strips style and event handlers', () => {
    const out = sanitizeHtml('<font color="#c0392b" style="color:blue" onmouseover="alert(1)">hot</font>')
    expect(out).toContain('color="#c0392b"')
    expect(out).not.toContain('style=')
    expect(out).not.toContain('onmouseover')
    expect(out).not.toContain('alert')
    expect(out).toContain('>hot</font>')
  })

  it('strips an invalid font color value', () => {
    const out = sanitizeHtml('<font color="red; background:url(javascript:alert(1))">x</font>')
    expect(out).not.toContain('color=')
    expect(out).not.toContain('javascript:')
    expect(out).toContain('>x</font>')
  })

  it('strips span style, class and id everywhere', () => {
    const out = sanitizeHtml('<span style="color:red" class="x" id="y">s</span><p class="z">t</p>')
    expect(out).toContain('<span>s</span>')
    expect(out).toContain('<p>t</p>')
    expect(out).not.toContain('style=')
    expect(out).not.toContain('class=')
    expect(out).not.toContain('id=')
  })

  it('unwraps unknown benign tags keeping their text', () => {
    const out = sanitizeHtml('<custom-tag>hello <b>world</b></custom-tag>')
    expect(out).not.toContain('custom-tag')
    expect(out).toContain('hello')
    expect(out).toContain('<b>world</b>')
  })

  it('drops a form together with its subtree', () => {
    const out = sanitizeHtml('<form><p>inside</p></form><p>out</p>')
    expect(out).not.toContain('inside')
    expect(out).toContain('<p>out</p>')
  })

  it('round-trips legacy plain text as inert escaped text', () => {
    const out = sanitizeHtml('1 < 2 & 3 > 2')
    expect(out).toContain('&lt;')
    expect(out).toContain('&amp;')
    expect(out).not.toContain('< 2')
    // Reading it back yields the original characters as text, never markup.
    const doc = new DOMParser().parseFromString(out, 'text/html')
    expect(doc.body.textContent).toBe('1 < 2 & 3 > 2')
    expect(doc.body.querySelector('*')).toBeNull()
  })

  it('keeps a data:image/png img', () => {
    const out = sanitizeHtml('<img src="data:image/png;base64,iVBORw0KGgo=" alt="dot">')
    expect(out).toContain('src="data:image/png;base64,iVBORw0KGgo="')
  })

  it('removes a data:image/svg+xml img entirely (SEC-006 raster-only)', () => {
    const out = sanitizeHtml('<img src="data:image/svg+xml,<svg onload=alert(1)>">')
    expect(out).not.toContain('<img')
    expect(out).not.toContain('svg')
  })

  it('removes a data:text/html img entirely', () => {
    const out = sanitizeHtml('<p>a</p><img src="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg=="><p>b</p>')
    expect(out).not.toContain('<img')
    expect(out).not.toContain('data:text')
    expect(out).toContain('<p>a</p>')
  })

  it('preserves nested allowed formatting', () => {
    const out = sanitizeHtml('<p>plain <b>bold <i>both</i></b> <u>under</u></p><ul><li>one</li></ul>')
    expect(out).toContain('<b>bold <i>both</i></b>')
    expect(out).toContain('<u>under</u>')
    expect(out).toContain('<li>one</li>')
  })

  it('returns an empty string for empty input', () => {
    expect(sanitizeHtml('')).toBe('')
  })
})

describe('embedVideoHtml', () => {
  it('normalizes a YouTube watch URL to a nocookie embed', () => {
    expect(embedVideoHtml('https://www.youtube.com/watch?v=abc123_-X')).toBe(
      '<iframe src="https://www.youtube-nocookie.com/embed/abc123_-X" width="560" height="315" allowfullscreen></iframe>',
    )
  })

  it('normalizes youtu.be and shorts URLs', () => {
    expect(embedVideoHtml('https://youtu.be/abc123')).toContain('youtube-nocookie.com/embed/abc123')
    expect(embedVideoHtml('https://www.youtube.com/shorts/abc123')).toContain('youtube-nocookie.com/embed/abc123')
  })

  it('normalizes a Vimeo URL to the player embed', () => {
    expect(embedVideoHtml('https://vimeo.com/12345')).toBe(
      '<iframe src="https://player.vimeo.com/video/12345" width="560" height="315" allowfullscreen></iframe>',
    )
  })

  it('returns null for anything else', () => {
    expect(embedVideoHtml('https://evil.example/watch?v=abc123')).toBeNull()
    expect(embedVideoHtml('not a url')).toBeNull()
    expect(embedVideoHtml('')).toBeNull()
    expect(embedVideoHtml('javascript:alert(1)')).toBeNull()
  })

  it('produces markup the sanitizer keeps', () => {
    const html = embedVideoHtml('https://www.youtube.com/watch?v=abc123')
    expect(html).not.toBeNull()
    expect(sanitizeHtml(html as string)).toContain('youtube-nocookie.com/embed/abc123')
  })
})
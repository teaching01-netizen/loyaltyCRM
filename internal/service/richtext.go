package service

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// Server-side rich-text sanitization for reward descriptions (SEC-006).
// The policy mirrors the browser sanitizer's allowlist exactly
// (web/src/shared/richtext/sanitize.ts) so editor-created content renders
// identically, with one deliberate tightening: data:image is restricted to
// raster subtypes (png/jpeg/gif/webp) — data:image/svg+xml is refused.
// The client sanitizer stays as a second layer; this write-time pass is
// the trust boundary, so direct API writes that bypass the editor cannot
// persist raw markup.
//
// bluemonday was chosen over a hand-rolled golang.org/x/net/html walker
// (the mXSS class lives in parser differentials — a maintained parser +
// policy engine is the safer dependency) and over a JS-runtime sanitizer
// (no runtime to embed in the single binary).
var richTextPolicy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "div", "span", "font", "b", "strong", "i", "em", "u", "s", "ul", "ol", "li", "a", "img", "iframe")
	// URL schemes mirror the client: links http/https/mailto, images
	// http/https plus raster data URIs, embeds https only (host-checked
	// by the iframe src regex below).
	p.RequireParseableURLs(true)
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowURLSchemeWithCustomPolicy("data", func(u *url.URL) bool {
		if u.RawQuery != "" || u.Fragment != "" {
			return false
		}
		mediaType := u.Opaque
		if i := strings.IndexAny(mediaType, ";,"); i >= 0 {
			mediaType = mediaType[:i]
		}
		switch strings.ToLower(mediaType) {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			return true
		}
		return false
	})
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("src").OnElements("img")
	p.AllowAttrs("alt", "title").OnElements("img")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^https://www\.youtube-nocookie\.com/embed/[\w-]+/?$|^https://player\.vimeo\.com/video/\d+/?$`)).OnElements("iframe")
	p.AllowAttrs("width", "height").Matching(regexp.MustCompile(`^\d+$`)).OnElements("iframe")
	p.AllowAttrs("allowfullscreen").OnElements("iframe")
	p.AllowAttrs("color").Matching(regexp.MustCompile(`^(#[0-9a-fA-F]{3}|#[0-9a-fA-F]{4}|#[0-9a-fA-F]{6}|#[0-9a-fA-F]{8}|[a-zA-Z]+)$`)).OnElements("font")
	return p
}()

// SanitizeRichText returns the sanitized form of admin-authored HTML.
func SanitizeRichText(html string) string {
	if html == "" {
		return ""
	}
	return richTextPolicy.Sanitize(html)
}

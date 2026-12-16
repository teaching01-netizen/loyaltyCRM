package service

import (
	"strings"
	"testing"
)

// SEC-006 policy matrix: dangerous payloads never survive; legitimate
// editor content (including sanctioned embeds) is preserved.
func TestSanitizeRichText(t *testing.T) {
	contains := func(s, sub string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(sub)) }
	cases := []struct {
		name    string
		in      string
		mustNot []string
		mustHas []string
	}{
		{"script element", `<p>hi<script>alert(1)</script></p>`, []string{"<script", "alert(1)"}, []string{"hi"}},
		{"event handler", `<p onclick="evil()">hi</p>`, []string{"onclick"}, []string{"hi"}},
		{"javascript href", `<a href="javascript:alert(1)">x</a>`, []string{"javascript:"}, []string{"x"}},
		{"svg payload", `<svg onload=alert(1)><circle/></svg>`, []string{"svg", "onload"}, nil},
		{"style element", `<style>body{background:red}</style>ok`, []string{"<style", "background:red"}, []string{"ok"}},
		{"off-allowlist iframe", `<iframe src="https://evil.example/embed/1"></iframe>`, []string{"evil.example"}, nil},
		{"youtube www iframe", `<iframe src="https://www.youtube.com/embed/abc"></iframe>`, []string{"youtube.com/embed"}, nil},
		{"data svg img", `<img src="data:image/svg+xml,<svg onload=alert(1)>">`, []string{"data:image/svg", "onload"}, nil},
		{"form", `<form action="https://evil.example"><input></form>after`, []string{"<form", "evil.example"}, []string{"after"}},
		{"object", `<object data="x.swf"></object>ok`, []string{"<object"}, []string{"ok"}},
		{"img onerror", `<img src="https://x.example/a.png" onerror="evil()">`, []string{"onerror"}, []string{"a.png"}},
		{"legit formatting", `<p><b>bold</b> <a href="https://school.example">link</a></p>`, nil, []string{"<b>bold</b>", "href=\"https://school.example\""}},
		{"youtube nocookie embed", `<iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" width="560" height="315" allowfullscreen></iframe>`, nil, []string{"youtube-nocookie.com/embed/dQw4w9WgXcQ", "560"}},
		{"vimeo embed", `<iframe src="https://player.vimeo.com/video/12345"></iframe>`, nil, []string{"player.vimeo.com/video/12345"}},
		{"raster data img", `<img src="data:image/png;base64,iVBORw0KGgo=">`, nil, []string{"data:image/png"}},
		{"font color kept", `<font color="#ff0000">red</font>`, nil, []string{"color=\"#ff0000\""}},
		{"font color style dropped", `<font color="red" style="x">red</font>`, []string{"style="}, []string{"red"}},
		{"mailto link", `<a href="mailto:a@b.co">mail</a>`, nil, []string{"mailto:a@b.co"}},
		{"unknown tag unwrapped", `<article><p>keep me</p></article>`, []string{"article"}, []string{"keep me"}},
		{"iframe bad dims", `<iframe src="https://player.vimeo.com/video/9" width="100%" height="315"></iframe>`, []string{"100%"}, []string{"player.vimeo.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := SanitizeRichText(tc.in)
			for _, bad := range tc.mustNot {
				if contains(out, bad) {
					t.Errorf("output contains %q: %s", bad, out)
				}
			}
			for _, good := range tc.mustHas {
				if !contains(out, good) {
					t.Errorf("output missing %q: %s", good, out)
				}
			}
		})
	}
}

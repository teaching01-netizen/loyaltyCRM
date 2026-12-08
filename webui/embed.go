// Package webui embeds the built single-page app, so the API and the app are one
// binary on one origin. That is what removes CORS, preflight and the cookie
// complexity of a second host.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files returns the built app rooted at the folder index.html lives in.
func Files() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}

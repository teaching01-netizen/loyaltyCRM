package legacy

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
)

// Outbound-fetch hardening for the legacy clients (SEC-010): the upstream
// is operator-configured, but a compromised or misconfigured origin must
// not be able to redirect the credentialed harvest clients off-host,
// downgrade https to http, or stream unbounded bodies into the api process
// (sync jobs run in-process).

const (
	// maxLegacyResponseBytes bounds sync/harvest JSON bodies.
	maxLegacyResponseBytes = 64 << 20
	// maxLegacyMediaBytes bounds one probed media file.
	maxLegacyMediaBytes = 32 << 20
	// maxArchiveEntryBytes bounds zip-entry reads from local lakes.
	maxArchiveEntryBytes = 256 << 20
)

// SameHostRedirectPolicy refuses redirects that leave the original
// request's host or downgrade https to http. The credentialed client
// shares this policy: its cookie jar is host-scoped by construction, and a
// cross-host hop would take credentials-adjacent requests somewhere the
// operator never configured.
func SameHostRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if req.URL.Host != via[0].URL.Host {
		return fmt.Errorf("legacy fetch: redirect to %s refused (original host %s)", req.URL.Host, via[0].URL.Host)
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("legacy fetch: redirect downgrades %s to %s", via[0].URL.Scheme, req.URL.Scheme)
	}
	if len(via) >= 5 {
		return fmt.Errorf("legacy fetch: too many redirects")
	}
	return nil
}

// ReadBounded reads rc fully but refuses bodies over max bytes instead of
// allocating without bound. Exported for cmd/harvest, which runs its own
// client copy.
func ReadBounded(rc io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(rc, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("response body exceeds %d bytes", max)
	}
	return b, nil
}

// mediaIDPattern is the whole shape a legacy media id may take before it
// enters a URL path: alphanumerics, dash, underscore — anything path-like
// (slashes, dots, traversal) is refused outright (SEC-010).
var mediaIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

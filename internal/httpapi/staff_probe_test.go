package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

// S07: deadlines attach where the route is registered (mount), so the
// stream carries none, both import families carry 120s, and ordinary
// handlers carry 30s — verified through the production registration path.
func TestStaffProbeDeadline(t *testing.T) {
	deadlines := map[string]time.Duration{}
	hasDeadline := map[string]bool{}
	record := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, q *http.Request) {
			if d, ok := q.Context().Deadline(); ok {
				deadlines[name] = time.Until(d)
				hasDeadline[name] = true
			}
		}
	}
	r := chi.NewRouter()
	mount(r, []route{
		{http.MethodGet, "/sessions/{sessionID}/stream", record("stream"), ""},
		{http.MethodPost, "/imports/enrollments", record("import"), ""},
		{http.MethodPost, "/points/presets/{presetID}/adjustments/import", record("preset"), ""},
		{http.MethodGet, "/courses", record("ordinary"), ""},
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/sessions/42/stream", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/imports/enrollments", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/points/presets/7/adjustments/import", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/courses", nil))

	if hasDeadline["stream"] {
		t.Errorf("stream got deadline %s", deadlines["stream"].Round(time.Second))
	}
	for _, name := range []string{"import", "preset"} {
		if !hasDeadline[name] || deadlines[name] < 119*time.Second {
			t.Errorf("%s got deadline %s (has=%v)", name, deadlines[name].Round(time.Second), hasDeadline[name])
		}
	}
	if !hasDeadline["ordinary"] || deadlines["ordinary"] > 35*time.Second || deadlines["ordinary"] < 25*time.Second {
		t.Errorf("ordinary got deadline %s (has=%v)", deadlines["ordinary"].Round(time.Second), hasDeadline["ordinary"])
	}
}
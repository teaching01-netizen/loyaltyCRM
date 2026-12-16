package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/warwick/checkin/internal/realtime"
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

// S07 production-router evidence: the deadlines users actually get come
// from mount() applied to the REAL route tables inside Router(), not
// from the synthetic table in TestStaffProbeDeadline above. Build the
// production router with a minimal Server (testRouter: handlers are
// registered, never invoked -- their nil services are never touched),
// walk every mounted route, and assert (a) each real staff route is
// mounted under /api/v1, (b) deadlineForPattern classifies its full
// production pattern exactly as it classifies the bare table pattern
// mount() saw, and (c) the spot routes carry the policy the comments
// promise: stream none, both import families 120s, ordinary 30s.
func TestStaffProbeProductionRouterDeadlineClassification(t *testing.T) {
	walked := map[string]string{}
	err := chi.Walk(testRouter(t), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		walked[method+" "+pattern] = pattern
		return nil
	})
	if err != nil {
		t.Fatalf("walk production router: %v", err)
	}

	// (a)+(b): every real staff route, mounted and classified identically
	// under its /api/v1 production pattern as under its table pattern.
	for _, ro := range (&Server{}).staffRoutes() {
		full, ok := walked[ro.method+" /api/v1"+ro.pattern]
		if !ok {
			t.Errorf("staff route %s %s not mounted in production router", ro.method, ro.pattern)
			continue
		}
		bareD, bareOK := deadlineForPattern(ro.pattern)
		fullD, fullOK := deadlineForPattern(full)
		if bareD != fullD || bareOK != fullOK {
			t.Errorf("%s %s: table pattern deadline (%s,%v) != production pattern %s deadline (%s,%v)",
				ro.method, ro.pattern, bareD, bareOK, full, fullD, fullOK)
		}
	}

	// (c): the policy spot-checks, on the production patterns.
	cases := []struct {
		key    string
		wantD  time.Duration
		wantOK bool
		why    string
	}{
		{"GET /api/v1/sessions/{sessionID}/stream", 0, false, "SSE stream must carry no request deadline"},
		{"POST /api/v1/points/presets/{presetID}/adjustments/import", importTimeout, true, "preset import family carries the import deadline"},
		{"GET /api/v1/courses", requestTimeout, true, "ordinary staff handler carries the ordinary deadline"},
	}
	for _, tc := range cases {
		pattern, ok := walked[tc.key]
		if !ok {
			t.Errorf("%s not in production router", tc.key)
			continue
		}
		d, has := deadlineForPattern(pattern)
		if d != tc.wantD || has != tc.wantOK {
			t.Errorf("%s (%s): deadline (%s,%v), want (%s,%v)", tc.key, tc.why, d, has, tc.wantD, tc.wantOK)
		}
	}
	// Every /imports/* route in the real table carries the import deadline.
	imports := 0
	for _, ro := range (&Server{}).staffRoutes() {
		if !strings.Contains(ro.pattern, "/imports/") {
			continue
		}
		imports++
		pattern, ok := walked[ro.method+" /api/v1"+ro.pattern]
		if !ok {
			t.Errorf("import route %s %s not mounted in production router", ro.method, ro.pattern)
			continue
		}
		if d, has := deadlineForPattern(pattern); !has || d != importTimeout {
			t.Errorf("import route %s: deadline (%s,%v), want (%s,true)", pattern, d, has, importTimeout)
		}
	}
	if imports == 0 {
		t.Fatal("no /imports/ routes found in the real staff table -- test is vacuous")
	}
}

// S07 stream evidence through the real handler: mount() with the real
// handleStream and a real Hub. The stream must carry NO context
// deadline (it lives until disconnect; a 30s deadline killed room
// screens -- S07), and cancelling the request context must unwind the
// handler and drop its subscription promptly. We do not wait out any
// 20s keepalive/45s TTL: deadline absence is observed directly at
// handler entry, and cancellation is driven by hand.
func TestStaffProbeStreamNoDeadlineCancelCleanup(t *testing.T) {
	hub := realtime.NewHub()
	s := &Server{Hub: hub}

	hasDeadline := make(chan bool, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, has := r.Context().Deadline()
		hasDeadline <- has
		s.handleStream(w, r)
	})
	r := chi.NewRouter()
	mount(r, []route{{http.MethodGet, "/sessions/{sessionID}/stream", handler, ""}})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/sessions/42/stream", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		r.ServeHTTP(rec, req)
	}()

	select {
	case has := <-hasDeadline:
		if has {
			t.Error("stream handler entered with a context deadline; mount must attach none to /stream")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream handler never entered")
	}

	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waitFor("subscriber to register", func() bool { return hub.SubscriberCount(42) == 1 })

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream handler did not exit promptly on request context cancel")
	}
	waitFor("subscriber to unregister", func() bool { return hub.SubscriberCount(42) == 0 })

	if rec.Code != http.StatusOK {
		t.Errorf("stream status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "retry:") {
		t.Errorf("stream body missing retry prelude: %q", rec.Body.String())
	}
}

type streamDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (w *streamDeadlineRecorder) SetWriteDeadline(d time.Time) error {
	w.deadlines = append(w.deadlines, d)
	return nil
}

func TestStreamBoundsEachWrite(t *testing.T) {
	hub := realtime.NewHub()
	hub.Publish(42, "checkin", 1)
	hub.Publish(42, "checkin", 2)
	s := &Server{Hub: hub}
	r := chi.NewRouter()
	r.Get("/sessions/{sessionID}/stream", s.handleStream)
	req := httptest.NewRequest(http.MethodGet, "/sessions/42/stream", nil)
	req.Header.Set("Last-Event-ID", "1")
	ctx, cancel := context.WithTimeout(req.Context(), 100*time.Millisecond)
	defer cancel()
	w := &streamDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(w, req.WithContext(ctx))
	if len(w.deadlines) != 2 || !strings.Contains(w.Body.String(), "id: 2") {
		t.Fatalf("deadlines=%v body=%s", w.deadlines, w.Body)
	}
}

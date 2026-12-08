package service

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// loginLimiter throttles the student login by the person, not by the process.
// One shared bucket made ten attempts a school-wide budget: a single script
// could lock out every student behind it. This keys the bucket by IP and by
// W-code, and keeps a separate ceiling so the map itself cannot be abused.
//
// It is one process's view. With several replicas the effective limit scales
// with them; a shared counter is the next step if that matters, and it is not
// worth a dependency for a school-sized deployment.
type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*loginLimit
	perKey  rate.Limit
	burst   int
	idle    time.Duration
	maxKeys int
	now     func() time.Time
	global  *rate.Limiter
}

type loginLimit struct {
	lim  *rate.Limiter
	seen time.Time
}

func newLoginLimiter(now func() time.Time) *loginLimiter {
	return &loginLimiter{
		entries: make(map[string]*loginLimit),
		perKey:  rate.Every(6 * time.Second),
		burst:   10,
		idle:    15 * time.Minute,
		// Two keys per student (IP and W-code), so a school of a few thousand
		// needs more than the old 4096 before the sweep can help. Fifty thousand
		// bounded entries is still a few megabytes.
		maxKeys: 50_000,
		now:     now,
		// A ceiling for memory and for a distributed script: 300 at once, then
		// 100 a second across the whole school. High enough for a corridor rush,
		// low enough that the map cannot be turned into a memory leak.
		global: rate.NewLimiter(rate.Every(10*time.Millisecond), 300),
	}
}

// Allow consumes one attempt from the global budget and from every key. Keys
// are the dimensions a person is identified by, for example their IP and the
// W-code they are trying.
func (l *loginLimiter) Allow(keys ...string) bool {
	now := l.now()
	if !l.global.AllowN(now, 1) {
		return false
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) >= l.maxKeys {
		l.sweep(now)
		if len(l.entries) >= l.maxKeys {
			return false
		}
	}

	for _, key := range keys {
		if key == "" {
			continue
		}
		entry, ok := l.entries[key]
		if !ok || now.Sub(entry.seen) > l.idle {
			entry = &loginLimit{lim: rate.NewLimiter(l.perKey, l.burst)}
			l.entries[key] = entry
		}
		entry.seen = now
		if !entry.lim.AllowN(now, 1) {
			return false
		}
	}
	return true
}

// sweep drops buckets nobody has touched for a while. It runs on demand, so the
// limiter owns no goroutine and no ticker.
func (l *loginLimiter) sweep(now time.Time) {
	for key, entry := range l.entries {
		if now.Sub(entry.seen) > l.idle {
			delete(l.entries, key)
		}
	}
}

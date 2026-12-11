package service

import (
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// loginLimiter throttles a login door by the person and by the network,
// not by the process alone: one shared bucket made ten attempts a
// school-wide budget that a single script could exhaust to lock out
// everyone. Callers pass dimensioned keys:
//
//   - "ip:<addr>"    generous (burst 120, then 1/s): a classroom starts
//     together behind one school NAT address, so a tight IP bucket locks
//     the corridor out. Cross-account guessing from one address is still
//     bounded by this bucket and the global ceiling below.
//   - "acct:<id>"    strict (burst 10, then 1 per 6s): one account may be
//     tried slowly, whoever is asking.
//   - anything else  the legacy perKey/burst pair (unprefixed keys).
//
// Every key must pass: a new IP cannot rescue an exhausted account bucket,
// and rotating accounts cannot rescue an exhausted IP bucket.
//
// It is one process's view. With several replicas the effective limit
// scales with them; a shared counter is the next step if that matters, and
// it is not worth a dependency for a school-sized deployment.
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
	if now == nil {
		now = time.Now
	}
	return &loginLimiter{
		entries: make(map[string]*loginLimit),
		perKey:  rate.Every(6 * time.Second),
		burst:   10,
		idle:    15 * time.Minute,
		// 50,000 bounded entries is still a few megabytes. The sweep is
		// on demand, so the limiter owns no goroutine and no ticker.
		maxKeys: 50_000,
		now:     now,
		// A ceiling for memory and for a distributed script: 300 at once,
		// then 100 a second across the whole school.
		global: rate.NewLimiter(rate.Every(10*time.Millisecond), 300),
	}
}

// bucketFor returns the refill and burst for a dimensioned key.
func (l *loginLimiter) bucketFor(key string) (rate.Limit, int) {
	switch {
	case strings.HasPrefix(key, "ip:"):
		return rate.Every(time.Second), 120
	case strings.HasPrefix(key, "acct:"):
		return rate.Every(6 * time.Second), 10
	default:
		return l.perKey, l.burst
	}
}

// Allow consumes one attempt from the global budget and from every key, or
// from none of them: every bucket is reserved first under the one mutex,
// and a rejection in any bucket rolls every reservation back, so a refused
// attempt spends nothing -- not the exhausted bucket's neighbour, not the
// global ceiling. Reservations that stand are the consumption.
func (l *loginLimiter) Allow(keys ...string) bool {
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) >= l.maxKeys {
		l.sweep(now)
		if len(l.entries) >= l.maxKeys {
			return false
		}
	}

	// Resolve (creating when new or idle-expired) every bucket up front, so
	// the reserve phase touches only token buckets, never the map.
	var buckets []*loginLimit
	for _, key := range keys {
		if key == "" {
			continue
		}
		entry, ok := l.entries[key]
		if !ok || now.Sub(entry.seen) > l.idle {
			limit, burst := l.bucketFor(key)
			entry = &loginLimit{lim: rate.NewLimiter(limit, burst)}
			l.entries[key] = entry
		}
		buckets = append(buckets, entry)
	}

	var held []*rate.Reservation
	rollback := func() {
		for _, res := range held {
			res.CancelAt(now)
		}
	}
	avail := func(res *rate.Reservation) bool {
		return res.OK() && res.DelayFrom(now) <= 0
	}

	global := l.global.ReserveN(now, 1)
	if !avail(global) {
		global.CancelAt(now)
		return false
	}
	held = append(held, global)

	for _, entry := range buckets {
		res := entry.lim.ReserveN(now, 1)
		if !avail(res) {
			res.CancelAt(now)
			rollback()
			return false
		}
		held = append(held, res)
	}

	for _, entry := range buckets {
		entry.seen = now
	}
	return true
}

// sweep drops buckets nobody has touched for a while.
func (l *loginLimiter) sweep(now time.Time) {
	for key, entry := range l.entries {
		if now.Sub(entry.seen) > l.idle {
			delete(l.entries, key)
		}
	}
}

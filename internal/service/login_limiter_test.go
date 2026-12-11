package service

import (
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// TestLoginLimiterRejectionConsumesNothing proves reserve-all-or-none: an
// attempt refused by one exhausted bucket spends no token from the other
// buckets it named, and no token from the global ceiling. The clock is
// frozen and refill is an hour, so no bucket refills during the test: every
// success below is paid for from the initial burst, and the global burst of
// three admits exactly the three successes the test makes.
func TestLoginLimiterRejectionConsumesNothing(t *testing.T) {
	clock := &testClock{at: time.Unix(0, 0)}
	l := newLoginLimiter(clock.now)
	l.perKey = rate.Every(time.Hour)
	l.burst = 1
	l.global = rate.NewLimiter(rate.Every(time.Hour), 3)

	// One success spends a and b, and one of the three global tokens.
	if !l.Allow("a", "b") {
		t.Fatal("first attempt refused")
	}
	// a is exhausted, so this is refused. If the refusal spent c's only
	// token or a global token, the next assertion would fail.
	if l.Allow("a", "c") {
		t.Fatal("attempt against exhausted bucket a passed")
	}
	if !l.Allow("d", "c") {
		t.Fatal("refusal consumed c (or the global budget)")
	}
	// c is now spent by the success above. A refusal against c must not
	// spend e or the last global token.
	if l.Allow("d2", "c") {
		t.Fatal("attempt against exhausted bucket c passed")
	}
	if !l.Allow("e", "f") {
		t.Fatal("refusal consumed e (or the global budget)")
	}
	// All three global tokens are spent by the three successes, so a fresh
	// pair is refused on the ceiling alone.
	if l.Allow("g", "h") {
		t.Fatal("attempt past the global ceiling passed")
	}
}

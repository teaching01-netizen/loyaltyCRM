package realtime

// Phase-1 reproductions for the production audit (2026-12-10): the hub must
// never silently drop events. A dropped event needs a resync signal the
// room screen can act on.

import (
	"testing"
	"time"
)

// Backlog larger than the subscriber buffer: Subscribe replays into a
// 32-event channel and discards the overflow. The subscriber must receive
// every replayed event or an explicit gap/resync indication -- never a
// silently truncated stream.
func TestReproHubBacklogOverflowIsNotSilent(t *testing.T) {
	h := NewHub()
	for i := 0; i < 50; i++ {
		h.Publish(5, "checkin", map[string]int{"n": i})
	}
	ch, cancel := h.Subscribe(5, 1)
	defer cancel()

	got := 0
	deadline := time.After(500 * time.Millisecond)
loop:
	for got < 49 {
		select {
		case _, ok := <-ch:
			if !ok {
				break loop
			}
			got++
		case <-deadline:
			break loop
		}
	}
	if got < 49 {
		t.Fatalf("backlog overflow: subscriber received %d of 49 replay events, remainder silently dropped", got)
	}
}

// After a process restart the new hub restarts event IDs at 1. A client
// reconnecting with Last-Event-ID from the old process must not receive
// fresh-process events as if the stream were continuous: the gap is
// invisible and events between the old tail and the new head vanish.
func TestReproHubStaleLastEventIDAfterRestart(t *testing.T) {
	old := NewHub()
	for i := 0; i < 5; i++ {
		old.Publish(9, "checkin", map[string]int{"n": i})
	}

	fresh := NewHub()
	ch, cancel := fresh.Subscribe(9, 5)
	defer cancel()
	fresh.Publish(9, "checkin", map[string]int{"n": 100})

	select {
	case ev := <-ch:
		if ev.ID <= 5 && ev.Type != "resync" && ev.Type != "sync" {
			t.Fatalf("after restart, client with Last-Event-ID=5 silently received fresh-process event id=%d type=%q as if continuous", ev.ID, ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("no event and no resync signal after restart")
	}
}

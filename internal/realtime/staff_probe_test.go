package realtime

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStaffProbeReconnect(t *testing.T) {
	h := NewHub()
	c, stop := h.Subscribe(42, 0)
	h.Publish(42, "checkin", "first")
	last := (<-c).ID
	stop()
	h.Publish(42, "checkin", "second")
	next, done := h.Subscribe(42, last)
	defer done()
	select {
	case <-next:
	default:
		t.Fatalf("missed second event and no resync after room recreated with id %d", last)
	}
}

// S08 restart continuity, zero prior events: a reconnect presenting any
// lastID>0 to a fresh, empty room (nextID==0, empty ring) must resync --
// every id it claims to have seen belongs to a previous process.
func TestStaffProbeZeroPriorEventsReconnectResyncs(t *testing.T) {
	for _, lastID := range []int64{1, 7} {
		h := NewHub()
		ch, cancel := h.Subscribe(55, lastID)
		select {
		case ev := <-ch:
			if ev.Type != "resync" {
				t.Fatalf("lastID=%d on empty room: first event type=%q id=%d, want resync", lastID, ev.Type, ev.ID)
			}
			if ev.ID <= lastID {
				t.Fatalf("lastID=%d on empty room: resync id=%d, want > lastID so ids stay monotonic", lastID, ev.ID)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatalf("lastID=%d on empty room: no resync delivered", lastID)
		}
		cancel()
	}
}

// S08 restart equality, documented residual ambiguity: a fresh hub that
// has published exactly lastID events is indistinguishable server-side
// from a continuous hub whose client is caught up (lastID == nextID and
// the ring covers the tail), so Subscribe sends neither a resync nor a
// replay and the next event continues the ids as if nothing restarted.
// There is no server generation in the id space to prove otherwise; the
// mitigation is client-side -- every reconnect refetches authoritative
// room state (room.tsx markOpen), so events published by the fresh
// process before this reconnect still converge via that refetch.
func TestStaffProbeRestartEqualityDocumentedAmbiguity(t *testing.T) {
	h := NewHub()
	const lastID = 5
	for i := 0; i < lastID; i++ {
		h.Publish(9, "checkin", map[string]int{"n": i})
	}
	ch, cancel := h.Subscribe(9, lastID)
	defer cancel()
	select {
	case ev := <-ch:
		t.Fatalf("equality case: unexpected event id=%d type=%q, want silence (caught-up is indistinguishable from restarted-at-exactly-lastID)", ev.ID, ev.Type)
	default:
	}
	h.Publish(9, "checkin", map[string]int{"n": 100})
	select {
	case ev := <-ch:
		if ev.ID != lastID+1 || ev.Type != "checkin" {
			t.Fatalf("equality case: next event id=%d type=%q, want id=%d checkin (the documented ambiguity)", ev.ID, ev.Type, lastID+1)
		}
	case <-time.After(time.Second):
		t.Fatal("equality case: live event after subscribe not delivered")
	}
}

// S08: two observers of one room each receive every event; cancelling one
// does not disturb the other, and the survivor keeps receiving.
func TestStaffProbeTwoObservers(t *testing.T) {
	h := NewHub()
	a, cancelA := h.Subscribe(21, 0)
	b, cancelB := h.Subscribe(21, 0)
	defer cancelB()

	h.Publish(21, "checkin", map[string]int{"n": 1})
	for name, ch := range map[string]<-chan Event{"a": a, "b": b} {
		select {
		case ev := <-ch:
			if ev.ID != 1 {
				t.Fatalf("observer %s: id=%d, want 1", name, ev.ID)
			}
		case <-time.After(time.Second):
			t.Fatalf("observer %s: missed shared event", name)
		}
	}

	cancelA()
	if got := h.SubscriberCount(21); got != 1 {
		t.Fatalf("after cancelling one observer: SubscriberCount=%d, want 1", got)
	}
	select {
	case _, ok := <-a:
		if ok {
			t.Fatal("cancelled observer a: channel stayed open with a pending event")
		}
	default:
		t.Fatal("cancelled observer a: channel not closed")
	}

	h.Publish(21, "checkin", map[string]int{"n": 2})
	select {
	case ev := <-b:
		if ev.ID != 2 {
			t.Fatalf("surviving observer b: id=%d, want 2", ev.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("surviving observer b: missed event after peer cancelled")
	}
}

// S08 race regression: concurrent Subscribe/cancel/publish racing idle
// eviction. Rooms are pre-filled past maxHubRooms (white-box, same
// package) so unsubscribe-triggered evictions fire throughout, deleting
// idle rooms to tombstones while other goroutines subscribe to and
// publish on rooms that may be evicted at any idle moment. Under -race
// this exercises the retired map (taken in Subscribe, written in
// evictIdleRooms) and the room registration check: a subscriber must
// never be added to a room evicted concurrently (orphan), which would
// hang its reads and lose events -- the final resync probe below fails
// if any subscription is stranded or the counters are corrupted.
func TestStaffProbeConcurrentSubscribeCancelEvictRace(t *testing.T) {
	h := NewHub()
	const target = int64(424242)
	for id := int64(1); id <= maxHubRooms+16; id++ {
		h.Publish(id, "checkin", map[string]int{"n": int(id)})
	}
	h.Publish(target, "checkin", map[string]int{"n": 0})

	var fresh atomic.Int64
	fresh.Store(1_000_000)
	var wg sync.WaitGroup
	worker := func(fn func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 60; i++ {
				fn(i)
			}
		}()
	}
	// Subscribers on the target room, with a stale-ish lastID so the
	// retired/resync path is taken whenever the room was evicted.
	for w := 0; w < 4; w++ {
		worker(func(i int) {
			ch, cancel := h.Subscribe(target, int64(i%3))
			// Drain whatever is already buffered without blocking.
		drain:
			for {
				select {
				case _, ok := <-ch:
					if !ok {
						break drain
					}
				default:
					break drain
				}
			}
			cancel()
		})
	}
	// Publishers on the target room.
	for w := 0; w < 2; w++ {
		worker(func(i int) {
			h.Publish(target, "checkin", map[string]int{"n": i})
		})
	}
	// Churn: each iteration mints a brand-new room (pushing the map back
	// over the bound) and unsubscribes from it, triggering eviction of
	// idle rooms -- potentially the target between its subscribers.
	for w := 0; w < 4; w++ {
		worker(func(i int) {
			id := fresh.Add(1)
			h.Publish(id, "checkin", map[string]int{"n": i})
			_, cancel := h.Subscribe(id, 0)
			cancel()
		})
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("concurrent subscribe/publish/evict workers wedged (possible orphan subscription or lock inversion)")
	}

	if got := h.SubscriberCount(target); got != 0 {
		t.Fatalf("after all cancels: SubscriberCount(target)=%d, want 0", got)
	}
	// A far-ahead lastID must always resync on a live room, proving the
	// target room (wherever it now lives) has a coherent counter and the
	// subscription registered on the room Publish will use.
	ch, cancel := h.Subscribe(target, 1<<40)
	defer cancel()
	select {
	case ev := <-ch:
		if ev.Type != "resync" {
			t.Fatalf("post-race probe: type=%q id=%d, want resync", ev.Type, ev.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("post-race probe: no resync for far-ahead lastID")
	}
	h.Publish(target, "checkin", map[string]int{"n": 999})
	select {
	case ev := <-ch:
		if ev.Type != "checkin" {
			t.Fatalf("post-race probe: live event type=%q, want checkin (subscriber stranded on an orphan room?)", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("post-race probe: live publish not delivered to subscriber (orphan room?)")
	}
}

package realtime

import (
	"sync"
	"testing"
	"time"
)

func TestPublishAndSubscribe(t *testing.T) {
	h := NewHub()
	ch, cancel := h.Subscribe(42, 0)
	defer cancel()

	h.Publish(42, "checkin", map[string]string{"wcode": "W240567"})

	select {
	case ev := <-ch:
		if ev.Type != "checkin" {
			t.Fatalf("type = %q", ev.Type)
		}
		if ev.ID != 1 {
			t.Fatalf("id = %d, want 1", ev.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("no event received")
	}
}

func TestRoomsAreIsolated(t *testing.T) {
	h := NewHub()
	a, cancelA := h.Subscribe(1, 0)
	defer cancelA()
	b, cancelB := h.Subscribe(2, 0)
	defer cancelB()

	h.Publish(1, "checkin", map[string]int{"n": 1})

	select {
	case <-a:
	case <-time.After(time.Second):
		t.Fatal("room 1 did not receive its own event")
	}

	select {
	case ev := <-b:
		t.Fatalf("room 2 received room 1's event: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestReplayAfterLastEventID(t *testing.T) {
	h := NewHub()
	for i := 0; i < 5; i++ {
		h.Publish(7, "checkin", map[string]int{"n": i})
	}

	ch, cancel := h.Subscribe(7, 3)
	defer cancel()

	// Events 4 and 5 were published after id 3.
	for _, want := range []int64{4, 5} {
		select {
		case ev := <-ch:
			if ev.ID != want {
				t.Fatalf("id = %d, want %d", ev.ID, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing replay for id %d", want)
		}
	}
}

func TestCancelClosesChannel(t *testing.T) {
	h := NewHub()
	ch, cancel := h.Subscribe(9, 0)
	cancel()

	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after cancel")
	}
	// A second cancel must not panic on a double close.
	cancel()
}

func TestSlowClientIsDropped(t *testing.T) {
	h := NewHub()
	ch, cancel := h.Subscribe(11, 0)
	defer cancel()

	// Publish past the buffer without reading: the subscriber is dropped and
	// its channel closed rather than blocking the publisher.
	for i := 0; i < subscriberBuffer+5; i++ {
		h.Publish(11, "checkin", map[string]int{"n": i})
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return // dropped, as intended
			}
		case <-deadline:
			t.Fatal("slow client was never dropped")
		}
	}
}

func TestConcurrentPublishIsSafe(t *testing.T) {
	h := NewHub()
	_, cancel := h.Subscribe(13, 0)
	defer cancel()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			h.Publish(13, "checkin", map[string]int{"n": n})
		}(i)
	}
	wg.Wait()
}

func TestFormatSSE(t *testing.T) {
	ev := Event{ID: 4, Type: "checkin", Data: []byte(`{"a":1}`)}
	got := FormatSSE(ev)
	want := "event: checkin\nid: 4\ndata: {\"a\":1}\n\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPublishBoundsUnwatchedRooms(t *testing.T) {
	h := NewHub()
	for id := int64(1); id <= 2*maxHubRooms; id++ {
		h.Publish(id, "checkin", id)
	}
	if len(h.rooms) > maxHubRooms {
		t.Fatalf("retained %d unwatched rooms", len(h.rooms))
	}
}

func TestReplayGapResyncDoesNotRewind(t *testing.T) {
	h := NewHub()
	for i := 0; i < ringSize+5; i++ {
		h.Publish(1, "checkin", i)
	}
	ch, cancel := h.Subscribe(1, 1)
	defer cancel()
	if ev := <-ch; ev.Type != "resync" {
		t.Fatalf("expected resync, got %s", ev.Type)
	}
	if len(ch) != 0 {
		t.Fatalf("queued %d stale events after resync", len(ch))
	}
}

func TestEvictedRoomResyncsEveryReturningReader(t *testing.T) {
	h := NewHub()
	for id := int64(1); id <= maxHubRooms+1; id++ {
		h.Publish(id, "checkin", id)
	}
	for id := int64(1); id <= maxHubRooms+1; id++ {
		if h.rooms[id] != nil {
			continue
		}
		h.Publish(id, "checkin", "new")
		for range 2 {
			ch, cancel := h.Subscribe(id, 1)
			defer cancel()
			select {
			case ev := <-ch:
				if ev.Type != "resync" || ev.ID <= 1 {
					t.Fatalf("unexpected replay: %+v", ev)
				}
			default:
				t.Fatal("missing resync")
			}
		}
		return
	}
	t.Fatal("expected an eviction")
}

func TestCloseAllRejectsLateSubscribers(t *testing.T) {
	h := NewHub()
	h.CloseAll()
	ch, cancel := h.Subscribe(7, 0)
	defer cancel()
	select {
	case _, open := <-ch:
		if open {
			t.Fatal("late subscriber received an event")
		}
	default:
		t.Fatal("late subscriber can hold shutdown open")
	}
}

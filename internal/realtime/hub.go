// Package realtime is a server-sent-events hub, one stream per class session.
//
// SSE rather than WebSocket because the traffic is server to client only: every
// client action is a REST mutation with a response. EventSource reconnects
// itself, honours Last-Event-ID, and needs no handshake and no second auth path.
//
// The hub is process-local memory: events publish only to subscribers of
// the handling process, and the replay ring does not survive a restart.
// A reconnecting client whose Last-Event-ID cannot be honoured (stale
// process, evicted ring gap) receives a synthetic 'resync' event first --
// its cue to refetch room state -- instead of silently missing events.
// Running more than one replica therefore needs an external fan-out bus;
// until then this module's contract is one process per deployment.
package realtime

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Event is one thing that happened in a room.
type Event struct {
	ID   int64
	Type string // checkin, qr, session
	Data json.RawMessage
	At   time.Time
}

// ringSize is how many events a reconnecting client can catch up on. A busy
// classroom produces a handful a second, so this covers a long outage.
const ringSize = 256

// subscriberBuffer is the per-subscriber channel capacity. It equals the
// ring size so a full replay always fits without dropping: Subscribe
// pushes its backlog under the room lock, and a backlog can be at most
// the ring. A live subscriber that falls a whole ring behind is still
// dropped (see Publish) and recovers via resync on reconnect. A teacher
// on bad wifi must not stall the room for everyone else.
const subscriberBuffer = ringSize

type subscriber struct {
	ch chan Event
}

type room struct {
	mu     sync.Mutex
	floor  int64
	nextID int64
	ring   []Event
	subs   map[*subscriber]struct{}
}

// Hub fans events out per session.
type Hub struct {
	mu    sync.RWMutex
	rooms map[int64]*room
	// New rooms start above all evicted IDs. A reconnect from an evicted
	// room must resync, without keeping a tombstone per historical room.
	evictedThrough int64
	closed         bool
}

// maxHubRooms bounds retained room state (S08). Rooms are retained across
// unsubscribe (below) so a reconnecting client replays from the ring
// instead of meeting a restarted counter; beyond this many rooms the
// idle ones are evicted.
const maxHubRooms = 1024

// NewHub builds an empty hub.
func NewHub() *Hub {
	return &Hub{rooms: make(map[int64]*room)}
}

// Always take h.mu before room.mu. Sends under these locks never block.

// getOrCreateRoomLocked returns the registered room for id, creating it.
// The caller must hold h.mu.
func (h *Hub) getOrCreateRoomLocked(id int64) *room {
	if r, ok := h.rooms[id]; ok {
		return r
	}
	r := &room{floor: h.evictedThrough, nextID: h.evictedThrough, subs: make(map[*subscriber]struct{})}
	h.rooms[id] = r
	return r
}

// Publish records an event and fans it out. It is called after the database
// transaction commits, never inside it: an event for a write that rolled back
// is a lie the client cannot recover from.
func (h *Hub) Publish(sessionID int64, eventType string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.getOrCreateRoomLocked(sessionID)
	r.mu.Lock()
	r.nextID++
	ev := Event{ID: r.nextID, Type: eventType, Data: data, At: time.Now()}

	r.ring = append(r.ring, ev)
	if len(r.ring) > ringSize {
		r.ring = r.ring[len(r.ring)-ringSize:]
	}

	for sub := range r.subs {
		select {
		case sub.ch <- ev:
		default:
			// Full buffer: this client is not keeping up. Drop it and let
			// EventSource reconnect, which replays from the ring.
			delete(r.subs, sub)
			close(sub.ch)
		}
	}
	idle := len(r.subs) == 0
	r.mu.Unlock()
	if idle {
		h.evictIdleRoomsLocked()
	}
}

// Subscribe returns a channel of events and a cancel function. Events after
// lastID are replayed first, which is what makes a reconnect lossless. When
// lastID cannot be honoured -- it is ahead of this process (a restart
// restarted the counters) or behind the oldest ring entry (the gap was
// evicted) -- a synthetic 'resync' event is delivered first and the room's
// counter jumps past lastID, so IDs stay monotonic for this client and it
// can refetch authoritative state instead of patching from a partial
// stream. The backlog (and any resync) is pushed while holding the room
// lock, so live events can never overtake replayed ones; the channel is
// ring-sized, so those sends cannot block.
func (h *Hub) Subscribe(sessionID int64, lastID int64) (<-chan Event, func()) {
	sub := &subscriber{ch: make(chan Event, subscriberBuffer)}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(sub.ch)
		return sub.ch, func() {}
	}
	r := h.getOrCreateRoomLocked(sessionID)
	r.mu.Lock()
	if lastID > 0 && resyncNeeded(r, lastID) {
		r.nextID = max(r.nextID, lastID) + 1
		ev := Event{ID: r.nextID, Type: "resync", Data: json.RawMessage(`{"resync":true}`), At: time.Now()}
		r.ring = append(r.ring, ev)
		if len(r.ring) > ringSize {
			r.ring = r.ring[len(r.ring)-ringSize:]
		}
		sub.ch <- ev
	} else if lastID > 0 {
		for _, ev := range r.ring {
			if ev.ID > lastID && ev.Type != "resync" {
				sub.ch <- ev
			}
		}
	}
	r.subs[sub] = struct{}{}
	r.mu.Unlock()
	h.mu.Unlock()

	cancel := func() {
		r.mu.Lock()
		if _, ok := r.subs[sub]; ok {
			delete(r.subs, sub)
			close(sub.ch)
		}
		r.mu.Unlock()
		h.mu.Lock()
		h.evictIdleRoomsLocked()
		h.mu.Unlock()
	}
	return sub.ch, cancel
}

// Active subscriptions can exceed the retention budget. Evict only idle rooms.
func (h *Hub) evictIdleRoomsLocked() {
	if len(h.rooms) <= maxHubRooms {
		return
	}
	for id, rm := range h.rooms {
		rm.mu.Lock()
		if len(rm.subs) == 0 {
			h.evictedThrough = max(h.evictedThrough, rm.nextID)
			delete(h.rooms, id)
		}
		rm.mu.Unlock()
		if len(h.rooms) <= maxHubRooms {
			return
		}
	}
}

// resyncNeeded reports whether lastID cannot be replayed continuously:
// ahead of every ID this process issued (restart), or behind the ring's
// oldest ID by more than the next expected event (eviction gap).
//
// The empty fresh room (nextID==0, empty ring) is the restart case at its
// starkest: any lastID>0 is ahead of nextID, so it resyncs.
//
// Residual ambiguity, by design: a fresh hub that has published exactly
// lastID events is indistinguishable server-side from a continuous hub
// whose client is simply caught up (lastID == nextID, ring covers the
// tail), so no resync is sent and the stream looks continuous. Without a
// server generation/epoch in the id space that cannot be proven here;
// the client mitigates it by refetching authoritative room state on
// every reconnect (see markOpen in web/src/routes/room.tsx).
func resyncNeeded(r *room, lastID int64) bool {
	if len(r.ring) == 0 || lastID > r.nextID || lastID <= r.floor {
		return true
	}
	return len(r.ring) > 0 && lastID < r.ring[0].ID-1
}

// SubscriberCount reports how many clients are watching a session, for
// metrics. It must not create the room as a side effect of measuring it.
func (h *Hub) SubscriberCount(sessionID int64) int {
	// h.mu before room.mu, held across both, so the room cannot be
	// evicted between the lookup and the count.
	h.mu.RLock()
	defer h.mu.RUnlock()
	r, ok := h.rooms[sessionID]
	if !ok {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.subs)
}

// CloseAll drains the hub permanently, including subscriptions racing shutdown.
func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, r := range h.rooms {
		r.mu.Lock()
		for sub := range r.subs {
			delete(r.subs, sub)
			close(sub.ch)
		}
		r.mu.Unlock()
	}
}

// FormatSSE writes one event in the wire format EventSource expects.
func FormatSSE(ev Event) string {
	return fmt.Sprintf("event: %s\nid: %d\ndata: %s\n\n", ev.Type, ev.ID, ev.Data)
}

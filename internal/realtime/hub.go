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
	nextID int64
	ring   []Event
	subs   map[*subscriber]struct{}
}

// Hub fans events out per session.
type Hub struct {
	mu    sync.RWMutex
	rooms map[int64]*room
}

// NewHub builds an empty hub.
func NewHub() *Hub { return &Hub{rooms: make(map[int64]*room)} }

func (h *Hub) room(id int64) *room {
	h.mu.RLock()
	r, ok := h.rooms[id]
	h.mu.RUnlock()
	if ok {
		return r
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if r, ok := h.rooms[id]; ok {
		return r
	}
	r = &room{subs: make(map[*subscriber]struct{})}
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

	r := h.room(sessionID)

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
	r.mu.Unlock()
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
	r := h.room(sessionID)
	sub := &subscriber{ch: make(chan Event, subscriberBuffer)}

	r.mu.Lock()
	if lastID > 0 && resyncNeeded(r, lastID) {
		r.nextID = max(r.nextID, lastID) + 1
		ev := Event{ID: r.nextID, Type: "resync", Data: json.RawMessage(`{"resync":true}`), At: time.Now()}
		r.ring = append(r.ring, ev)
		if len(r.ring) > ringSize {
			r.ring = r.ring[len(r.ring)-ringSize:]
		}
		sub.ch <- ev
	}
	if lastID > 0 {
		for _, ev := range r.ring {
			if ev.ID > lastID && ev.Type != "resync" {
				sub.ch <- ev
			}
		}
	}
	r.subs[sub] = struct{}{}
	r.mu.Unlock()

	cancel := func() {
		r.mu.Lock()
		if _, ok := r.subs[sub]; ok {
			delete(r.subs, sub)
			close(sub.ch)
		}
		empty := len(r.subs) == 0
		r.mu.Unlock()
		if empty {
			// Nobody is watching: forget the room so the map cannot grow
			// with every class ever opened. A later reconnect starts a
			// fresh counter and, if it presents a stale Last-Event-ID,
			// lands on the resync path above.
			h.mu.Lock()
			if cur, ok := h.rooms[sessionID]; ok && cur == r {
				delete(h.rooms, sessionID)
			}
			h.mu.Unlock()
		}
	}
	return sub.ch, cancel
}

// resyncNeeded reports whether lastID cannot be replayed continuously:
// ahead of every ID this process issued (restart), or behind the ring's
// oldest ID by more than the next expected event (eviction gap).
func resyncNeeded(r *room, lastID int64) bool {
	if lastID > r.nextID {
		return true
	}
	return len(r.ring) > 0 && lastID < r.ring[0].ID-1
}

// SubscriberCount reports how many clients are watching a session, for
// metrics. It must not create the room as a side effect of measuring it.
func (h *Hub) SubscriberCount(sessionID int64) int {
	h.mu.RLock()
	r, ok := h.rooms[sessionID]
	h.mu.RUnlock()
	if !ok {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.subs)
}

// CloseAll ends every subscription, so EventSource reconnects against the new
// instance during a deploy instead of holding a dead connection.
func (h *Hub) CloseAll() {
	h.mu.RLock()
	rooms := make([]*room, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.RUnlock()

	for _, r := range rooms {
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

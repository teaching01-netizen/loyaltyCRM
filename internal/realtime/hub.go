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
	// retired remembers the last issued event id of a room evicted for
	// size (S08): a reconnect presenting an older id must resync, because
	// its counter restarted and ids alone cannot prove continuity.
	retired map[int64]int64
}

// maxHubRooms bounds retained room state (S08). Rooms are retained across
// unsubscribe (below) so a reconnecting client replays from the ring
// instead of meeting a restarted counter; beyond this many rooms the
// idle ones are evicted to tombstones.
const maxHubRooms = 1024

// NewHub builds an empty hub.
func NewHub() *Hub {
	return &Hub{rooms: make(map[int64]*room), retired: make(map[int64]int64)}
}

// Lock order, everywhere: h.mu before room.mu. Subscribe and Publish hold
// h.mu (write) across the room lock, the registration check, and the
// retired-tombstone take, so evictIdleRooms (which also takes h.mu before
// room.mu) can never delete a room between the lookup and the use of it --
// the orphan-room race where a subscriber landed in a room no longer in
// h.rooms and silently missed every later event, and the retired-map race
// where Subscribe read h.retired under room.mu while eviction wrote it
// under h.mu (S08). The sends made under these locks are non-blocking:
// replay fits the ring-sized buffer (see Subscribe) and live fan-out uses
// a select/default drop, so holding h.mu never waits on a client.

// getOrCreateRoomLocked returns the registered room for id, creating it.
// The caller must hold h.mu.
func (h *Hub) getOrCreateRoomLocked(id int64) *room {
	if r, ok := h.rooms[id]; ok {
		return r
	}
	r := &room{subs: make(map[*subscriber]struct{})}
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

	// Holding h.mu across the room lock makes eviction impossible
	// mid-publish (evictIdleRooms needs h.mu to delete); the registration
	// re-check is then a proof, and the retry covers any future caller
	// that mutates h.rooms without that discipline.
	for {
		h.mu.Lock()
		r := h.getOrCreateRoomLocked(sessionID)
		r.mu.Lock()
		if h.rooms[sessionID] != r {
			r.mu.Unlock()
			h.mu.Unlock()
			continue
		}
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
		h.mu.Unlock()
		return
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

	// Register under h.mu (before room.mu), verifying the room is still
	// the registered one before adding the subscriber: eviction needs
	// h.mu to delete a room, so it cannot interleave here, and the
	// re-check + retry covers any path that bypasses that discipline.
	// The retired take happens under the same h.mu hold, never under
	// room.mu alone (the S08 race). Retrying reuses sub untouched:
	// the check precedes every send and the tombstone take, so a retry
	// replays from scratch on the fresh room.
	var r *room
	for {
		h.mu.Lock()
		r = h.getOrCreateRoomLocked(sessionID)
		r.mu.Lock()
		if h.rooms[sessionID] != r {
			r.mu.Unlock()
			h.mu.Unlock()
			continue
		}
		_, wasRetired := h.retired[sessionID]
		if wasRetired {
			delete(h.retired, sessionID)
		}
		if lastID > 0 && (wasRetired || resyncNeeded(r, lastID)) {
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
		h.mu.Unlock()
		break
	}

	cancel := func() {
		r.mu.Lock()
		if _, ok := r.subs[sub]; ok {
			delete(r.subs, sub)
			close(sub.ch)
		}
		r.mu.Unlock()
		// S08: the room is RETAINED with its counter and ring. Deleting it
		// on the last unsubscribe restarted ids at 1 on the next publish,
		// so a client reconnecting with Last-Event-ID 1 saw neither the
		// missed event nor a resync and stopped polling — silently
		// missing check-ins. Retention is bounded by evictIdleRooms:
		// evicted rooms leave a tombstone that forces a resync.
		h.evictIdleRooms(sessionID)
	}
	return sub.ch, cancel
}

// evictIdleRooms bounds retained rooms (S08): with no subscribers and
// the map past maxHubRooms, idle rooms are evicted to tombstones. The
// room just used is never evicted by its own unsubscribe.
func (h *Hub) evictIdleRooms(keep int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.rooms) <= maxHubRooms {
		return
	}
	if h.retired == nil {
		h.retired = map[int64]int64{}
	}
	for id, rm := range h.rooms {
		if len(h.rooms) <= maxHubRooms {
			break
		}
		if id == keep {
			continue
		}
		// h.mu is already held (lock order h.mu before room.mu), and
		// Subscribe/Publish register only under h.mu, so no new
		// subscriber or publisher can land on rm while it is checked
		// and deleted here. The tombstone write and the map delete stay
		// inside the room lock as well, so the idle verdict, the last
		// issued id, and the eviction are one atomic step w.r.t. the
		// room lock (cancel, which takes room.mu alone, serializes here).
		rm.mu.Lock()
		if len(rm.subs) == 0 {
			h.retired[id] = rm.nextID
			delete(h.rooms, id)
		}
		rm.mu.Unlock()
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
	if lastID > r.nextID {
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

// CloseAll ends every subscription, so EventSource reconnects against the new
// instance during a deploy instead of holding a dead connection.
func (h *Hub) CloseAll() {
	// h.mu (read) before room.mu, held across the snapshot and the
	// closes: Subscribe/Publish register only under h.mu (write) and
	// eviction deletes only under h.mu (write), so no subscriber can be
	// added to -- or room removed from -- the set being closed.
	h.mu.RLock()
	defer h.mu.RUnlock()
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

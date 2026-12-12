package realtime

import "testing"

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

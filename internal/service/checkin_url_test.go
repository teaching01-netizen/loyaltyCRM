package service

import (
	"context"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/qr"
)

func TestClassroomQRContainsCheckInURL(t *testing.T) {
	const origin = "https://students.example.org"
	gen := qr.New([]byte("test-room-key"), time.Minute)
	room := Room{deps{qr: gen, qrSize: 480, rotations: 5, now: time.Now}}
	for _, rotation := range []int16{0, 1, 4} {
		payload, err := room.qrPayload(WithCheckInOrigin(context.Background(), origin), 17, rotation, 1)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := qr.RenderSVG(origin+"/checkin/"+payload.Token, 480)
		if err != nil || expected != payload.SVG {
			t.Fatalf("rotation %d did not render a check-in link", rotation)
		}
		if _, err := gen.Verify(payload.Token, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

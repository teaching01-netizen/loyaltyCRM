package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
)

// SEC-002: unauthenticated login failures are indistinguishable (unknown
// wcode, wrong phone, terminated-with-correct-phone, expired-with-correct-
// phone all present the identical status/code/title/detail), and every
// post-limiter attempt is recorded without credential values.
func TestIssueLoginUniformFailuresAndAttempts(t *testing.T) {
	ctx := context.Background()
	crypto := TestPhoneCrypto()
	fixed := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return fixed }

	mkStudent := func(wcode, phone string, active bool, expires *time.Time) domain.Student {
		enc, _ := crypto.Encrypt(phone)
		return domain.Student{
			ID: uuid.New(), WCode: wcode, FullName: "Test Kid", IsActive: active, ExpiresAt: expires,
			PhoneHash: crypto.Hash(phone), PhoneEnc: enc,
		}
	}
	past := fixed.Add(-time.Hour)
	cases := []struct {
		name    string
		student *domain.Student // nil = unknown wcode
		phone   string
	}{
		{"unknown wcode", nil, "0810000567"},
		{"wrong phone", func() *domain.Student { s := mkStudent("W240567", "0810000567", true, nil); return &s }(), "0829999999"},
		{"terminated correct phone", func() *domain.Student { s := mkStudent("W240568", "0810000568", false, nil); return &s }(), "0810000568"},
		{"expired correct phone", func() *domain.Student { s := mkStudent("W240569", "0810000569", true, &past); return &s }(), "0810000569"},
	}
	var wantShape string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			students := &proveStudents{byWCode: map[string]domain.Student{}, byID: map[uuid.UUID]domain.Student{}, enrolled: map[uuid.UUID]bool{}}
			sessions := &proveSessions{}
			wcode := "W999999"
			if tc.student != nil {
				students.add(*tc.student, true)
				wcode = tc.student.WCode
			}
			gen := qr.New([]byte("test-secret-test-secret-test-secret"), time.Minute)
			svc := NewCapability(students, sessions, &proveCourses{}, gen, &proveRotations{}, 30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, clock, crypto)
			_, err := svc.IssueLogin(ctx, wcode, tc.phone, "203.0.113.7", "test")
			if err == nil {
				t.Fatal("login unexpectedly succeeded")
			}
			e := errs.As(err)
			shape := string(e.Code) + "|" + e.Title + "|" + e.Detail + "|" + string(rune(e.Status))
			if wantShape == "" {
				wantShape = shape
			} else if shape != wantShape {
				t.Errorf("failure shape differs: got %q want %q (code %s)", shape, wantShape, e.Code)
			}
			if len(sessions.attempts) != 1 || sessions.attempts[0].succeeded || sessions.attempts[0].door != "login" || sessions.attempts[0].wcode != wcode {
				t.Errorf("attempt not recorded as expected: %+v", sessions.attempts)
			}
		})
	}

	// Success path: parent-phone slot also signs in (recomputation against
	// either hash), and the success is recorded.
	students := &proveStudents{byWCode: map[string]domain.Student{}, byID: map[uuid.UUID]domain.Student{}, enrolled: map[uuid.UUID]bool{}}
	sessions := &proveSessions{}
	active := mkStudent("W240570", "0810000570", true, nil)
	parentEnc, _ := crypto.Encrypt("0899999999")
	active.ParentPhoneHash = crypto.Hash("0899999999")
	active.ParentPhoneEnc = parentEnc
	students.add(active, true)
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), time.Minute)
	svc := NewCapability(students, sessions, &proveCourses{}, gen, &proveRotations{}, 30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, clock, crypto)
	if _, err := svc.IssueLogin(ctx, "W240570", "0899999999", "203.0.113.7", "test"); err != nil {
		t.Fatalf("parent-phone login: %v", err)
	}
	if len(sessions.attempts) != 1 || !sessions.attempts[0].succeeded {
		t.Fatalf("success not recorded: %+v", sessions.attempts)
	}
}

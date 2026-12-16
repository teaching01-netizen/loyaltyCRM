package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// SEC-006 DB proof: a direct service-layer write (the API boundary, no
// editor involved) can only persist sanitized markup, while legitimate
// editor content — sanctioned embeds included — survives.
func TestRewardDescriptionSanitizedAtWriteDB(t *testing.T) {
	pool := testdb.Open(t)
	db := store.New(pool)
	ctx := context.Background()
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	var roleID int64
	if err := pool.QueryRow(ctx, `insert into roles (name, permissions) values ($1, ARRAY['home']::text[]) returning id`, "Richtext role "+tag).Scan(&roleID); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into users (email, full_name, password_hash, role_id) values ($1, 'Rich Text Admin', 'x', $2) returning id`, "richtext-"+tag+"@test.local", roleID).Scan(&actorID); err != nil {
		t.Fatalf("seed actor: %v", err)
	}
	actor := domain.User{ID: actorID, IsActive: true}
	admin := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil, service.TestPhoneCrypto())

	starts := time.Now().AddDate(0, 0, -1)
	ends := time.Now().AddDate(0, 1, 0)
	payload := `<p onclick="evil()">Prize<script>alert(1)</script></p><svg onload=alert(2)></svg><a href="javascript:alert(3)">bad</a><iframe src="https://evil.example/x"></iframe><img src="data:image/svg+xml,<svg onload=alert(4)>">`
	id, err := admin.Rewards.CreateReward(ctx, service.RewardDraft{
		Name: "Prize " + tag, Description: payload, Points: 10, StartsOn: starts, EndsOn: ends,
	}, actor)
	if err != nil {
		t.Fatalf("create reward: %v", err)
	}
	var stored string
	if err := pool.QueryRow(ctx, `select description from rewards where id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "alert(1)", "onclick", "javascript:", "<svg", "onload", "evil.example", "data:image/svg"} {
		if strings.Contains(strings.ToLower(stored), strings.ToLower(bad)) {
			t.Errorf("stored description contains %q: %s", bad, stored)
		}
	}
	if !strings.Contains(stored, "Prize") {
		t.Errorf("legitimate text lost: %s", stored)
	}

	// Legitimate editor content — the exact embed form the editor emits —
	// persists with its src intact.
	legit := `<p>Well done</p><iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" width="560" height="315" allowfullscreen></iframe>`
	if err := admin.Rewards.UpdateReward(ctx, id, service.RewardDraft{
		Name: "Prize " + tag, Description: legit, Points: 10, StartsOn: starts, EndsOn: ends,
	}, actor); err != nil {
		t.Fatalf("update reward: %v", err)
	}
	if err := pool.QueryRow(ctx, `select description from rewards where id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored, "youtube-nocookie.com/embed/dQw4w9WgXcQ") || !strings.Contains(stored, "Well done") {
		t.Errorf("legitimate embed not preserved: %s", stored)
	}
}

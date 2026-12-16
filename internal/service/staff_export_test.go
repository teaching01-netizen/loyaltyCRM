package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// S17: a redemption export matching more than the 10,000-row ceiling is
// refused whole (before any CSV is written by the handler) instead of
// silently truncating; at the ceiling it completes.
func TestStaffProbeExportQueueOverflow(t *testing.T) {
	pool := openIsolatedMigDB(t)
	db := store.New(pool)
	ctx := context.Background()

	var studentID uuid.UUID
	wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
	ph0812 := service.TestPhoneCrypto().Hash("0812345678")
	pe0812, _ := service.TestPhoneCrypto().Encrypt("0812345678")
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc) values ($1, 'Export', 'Kid', $2, $3) returning id`, wcode, ph0812, pe0812).Scan(&studentID); err != nil {
		t.Fatal(err)
	}
	var rewardID int64
	if err := pool.QueryRow(ctx, `insert into rewards (name, points, starts_on, ends_on) values ($1, 10, '2026-01-01', '2027-12-31') returning id`, "Export reward "+uuid.NewString()[:8]).Scan(&rewardID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into redemptions (student_id, reward_id, points, status, created_at)
		select $1, $2, 10, 'awaiting', now() - (g || ' seconds')::interval from generate_series(1, 10001) g`, studentID, rewardID); err != nil {
		t.Fatalf("seed 10001 redemptions: %v", err)
	}

	svc := service.NewRewards(db, db.Rewards(), nil)
	_, err := svc.ExportQueue(ctx, service.QueueFilter{RewardID: &rewardID})
	if err == nil || !strings.Contains(err.Error(), "Too many rows") {
		t.Fatalf("10001-row export err = %v, want refusal guidance", err)
	}

	if _, err := pool.Exec(ctx, `delete from redemptions where id in (select id from redemptions where reward_id = $1 order by id desc limit 2)`, rewardID); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ExportQueue(ctx, service.QueueFilter{RewardID: &rewardID})
	if err != nil {
		t.Fatalf("9999-row export: %v", err)
	}
	if len(rows) != 9999 {
		t.Fatalf("export rows = %d, want 9999 (complete)", len(rows))
	}
}

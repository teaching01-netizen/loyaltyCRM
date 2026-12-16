package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/testdb"
)

// RebalanceAll rebuilds every representable balance from the ledger and names
// the students whose ledger sums below zero (which the balance >= 0 check
// cannot hold) in a NegativeLedgerError. Before this, one such row aborted
// the single UPDATE with a raw constraint violation, so reconcile -fix
// repaired nobody and named no one.
func TestRebalanceRepairsRepresentableAndNamesNegative(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	points := NewPoints(pool)

	drifted, _ := insertRebalanceStudent(t, pool, "Drifted", 5)
	impossible, impossibleWCode := insertRebalanceStudent(t, pool, "Impossible", -3)

	n, err := points.RebalanceAll(ctx)
	var negative *NegativeLedgerError
	if !errors.As(err, &negative) {
		t.Fatalf("rebalance: got err %v, want *NegativeLedgerError (repaired %d)", err, n)
	}
	if !strings.Contains(strings.Join(negative.WCodes, ","), impossibleWCode) {
		t.Fatalf("negative students %v do not name %s", negative.WCodes, impossibleWCode)
	}

	var balance int32
	if err := pool.QueryRow(ctx, `select balance from point_balances where student_id = $1`, drifted).Scan(&balance); err != nil {
		t.Fatalf("drifted balance: %v", err)
	}
	if balance != 5 {
		t.Fatalf("representable student's balance = %d, want 5 (repaired from its ledger)", balance)
	}

	if err := pool.QueryRow(ctx, `select balance from point_balances where student_id = $1`, impossible).Scan(&balance); err != nil {
		t.Fatalf("impossible balance: %v", err)
	}
	if balance != 0 {
		t.Fatalf("negative-ledger student's balance changed to %d, want untouched 0", balance)
	}
}

// insertRebalanceStudent creates a student with one adjustment ledger row of
// points (the balance cache stays at its seeded 0, i.e. drifted from the
// ledger). It returns the id and W-code.
func insertRebalanceStudent(t *testing.T, pool *pgxpool.Pool, first string, points int) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	var wcode string
	for attempt := 0; ; attempt++ {
		wcode = fmt.Sprintf("W%06d", rand.IntN(1000000))
		err := pool.QueryRow(ctx, `
			insert into students (wcode, first_name_en, last_name_en)
			values ($1, $2, 'Rebalance') returning id`, wcode, first).Scan(&id)
		if err == nil {
			break
		}
		if !IsUniqueViolation(err, "students_wcode_key") || attempt >= 10 {
			t.Fatalf("student: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `
		insert into points_ledger (student_id, points, origin, description)
		values ($1, $2, 'adjustment', 'rebalance probe')`, id, points); err != nil {
		t.Fatalf("ledger probe: %v", err)
	}
	return id, wcode
}

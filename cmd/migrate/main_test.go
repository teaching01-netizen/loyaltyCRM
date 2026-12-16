package main

import (
	"context"
	"testing"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/testdb"
)

func TestBackfillPhonesResumesAcrossPages(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 1)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `
		create temporary table students(id uuid primary key default gen_random_uuid(),
			phone text, parent_phone text, phone_hash text, phone_enc text,
			parent_phone_hash text, parent_phone_enc text);
		insert into students(phone) select '0812345678' from generate_series(1,501);
		insert into students(phone, parent_phone_hash) values ('', 'preserved')`)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{QRSecret: []byte("test-only-key-for-backfill-pages")}
	for range 2 {
		if err := backfillPhones(ctx, pool, cfg); err != nil {
			t.Fatal(err)
		}
	}
	var remaining, converted, preserved int
	err = pool.QueryRow(ctx, `select count(phone), count(phone_hash) filter(where phone_enc is not null),
		count(*) filter(where parent_phone_hash='preserved') from students`).Scan(&remaining, &converted, &preserved)
	if err != nil || remaining != 0 || converted != 501 || preserved != 1 {
		t.Fatalf("remaining=%d converted=%d preserved=%d err=%v", remaining, converted, preserved, err)
	}
}

package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Doc 10 phase 5: LoadMediaDir COPY semantics match the old per-row
// INSERT (png/jpeg only, jpg normalized, dup id once, missing/gif
// skipped). Runs inside a tx that rolls back.
func TestLoadMediaDirCopy(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()

	dir := t.TempDir()
	pngID := uuid.New()
	jpgID := uuid.New()
	gifID := uuid.New()
	missingID := uuid.New()
	for id, data := range map[uuid.UUID][]byte{
		pngID: {0x89, 'P', 'N', 'G'},
		jpgID: {0xff, 0xd8, 0xff},
		gifID: []byte("GIF89a"),
	} {
		if err := os.WriteFile(filepath.Join(dir, id.String()+".bin"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := fmt.Sprintf(
		`{"id":%q,"status":"ok","content_type":"image/png"}`+"\n"+
			`{"id":%q,"status":"ok","content_type":"image/jpg"}`+"\n"+
			`{"id":%q,"status":"ok","content_type":"image/png"}`+"\n"+
			`{"id":%q,"status":"ok","content_type":"image/gif"}`+"\n"+
			`{"id":%q,"status":"ok","content_type":"image/png"}`+"\n"+
			`{"id":%q,"status":"not-found"}`+"\n",
		pngID, jpgID, pngID, gifID, missingID, uuid.New())
	if err := os.WriteFile(filepath.Join(dir, "manifest.jsonl"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	loaded, skipped, err := LoadMediaDir(ctx, tx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != 2 || skipped != 2 {
		t.Fatalf("loaded=%d skipped=%d, want 2/2 (gif + missing skipped, dup ignored)", loaded, skipped)
	}
	var n int
	if err := tx.QueryRow(ctx, "select count(*) from media_assets where id in ($1,$2)", pngID, jpgID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("media_assets rows in tx = %d, want 2", n)
	}
	var ct string
	if err := tx.QueryRow(ctx, "select content_type from media_assets where id = $1", jpgID).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	if ct != "image/jpeg" {
		t.Fatalf("jpg content_type = %q, want normalized image/jpeg", ct)
	}
	// No manifest: no-op, as before.
	if loaded, skipped, err := LoadMediaDir(ctx, tx, t.TempDir()); err != nil || loaded != 0 || skipped != 0 {
		t.Fatalf("no-manifest LoadMediaDir = %d/%d err=%v, want 0/0 nil", loaded, skipped, err)
	}
}

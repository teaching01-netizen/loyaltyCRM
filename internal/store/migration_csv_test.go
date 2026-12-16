package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/warwick/checkin/internal/testdb"
)

func TestCopyDerivedCSVStreamsAndReportsLateError(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Open(t)
	path := filepath.Join(t.TempDir(), "rows.csv")
	spec := DerivedSpec{Schema: "pg_temp", Table: "csv_test", Columns: []string{"a", "b"}}
	for _, malformed := range []bool{false, true} {
		func() {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "create temporary table csv_test(a text, b text)"); err != nil {
				t.Fatal(err)
			}
			data := "a,b\n1,\"two, fields\"\n2,three\n"
			if malformed {
				data += "3,\"unfinished"
			}
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			n, err := copyDerivedCSV(ctx, tx, path, spec)
			if malformed {
				if err == nil {
					t.Fatal("accepted malformed trailing record")
				}
				return
			}
			if err != nil || n != 2 {
				t.Fatalf("copied %d: %v", n, err)
			}
			var first string
			if err := tx.QueryRow(ctx, "select b from csv_test where a='1'").Scan(&first); err != nil || first != "two, fields" {
				t.Fatalf("first=%q err=%v", first, err)
			}
		}()
	}
}

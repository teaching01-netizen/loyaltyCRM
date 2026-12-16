package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

// Keep the count and rows on identical joins and predicates. Cursor and export
// callers omit page and pay no count cost.
func queryPage(ctx context.Context, db Querier, page *domain.Page, limit int, columns, source, ordering string, args ...any) (pgx.Rows, error) {
	if page != nil {
		if err := db.QueryRow(ctx, "select count(*) "+source, args...).Scan(&page.Total); err != nil {
			return nil, err
		}
	}
	sql := columns + " " + source + " " + ordering + fmt.Sprintf(" limit $%d offset $%d", len(args)+1, len(args)+2)
	args = append(args, limit, page.Offset(limit))
	return db.Query(ctx, sql, append([]any{pgx.QueryExecModeExec}, args...)...)
}

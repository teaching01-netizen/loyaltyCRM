package store

import "log/slog"

// logContinue records a best-effort failure and lets the caller continue.
// Here it covers transaction rollback, where the real error (or panic) is
// already being returned and a rollback failure adds nothing actionable.
//
// offcut: slog's default logger; Wave 4 injects real loggers into services.
func logContinue(op string, err error) {
	if err != nil {
		slog.Warn("best-effort operation failed; continuing", "op", op, "err", err)
	}
}

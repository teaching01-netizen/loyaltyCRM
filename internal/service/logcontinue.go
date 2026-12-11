package service

import "log/slog"

// logContinue records a best-effort failure and lets the caller continue.
// It is for operations whose failure must not change the outcome already
// decided (login-attempt audit rows, expired-session cleanup, session
// touching): refusing the sign-in or the authenticated request over one of
// them would be the worse failure. Critical-path errors propagate instead
// of coming here.
//
// offcut: slog's default logger; Wave 4 injects real loggers into services.
func logContinue(op string, err error) {
	if err != nil {
		slog.Warn("best-effort operation failed; continuing", "op", op, "err", err)
	}
}

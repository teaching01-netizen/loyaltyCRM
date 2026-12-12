# Runbook: QR cycle-generation cutover (migration 0016)

Finding 09 bound QR tokens to a persistent per-session cycle generation
(`attendance_sessions.qr_cycle_generation`, migration `0016`). Tokens issued
before the cutover are a different (shorter) format and are **refused** by
the new binary even with a valid MAC; tokens issued by the new binary are
refused by the old binary. There is no mixed-version window for already
displayed codes.

## Deploy procedure

1. **Announce a scan pause** for live rooms (a few minutes). Checked-in
   students are unaffected; only scanning is briefly interrupted.
2. Back up the database (normal release backup).
3. Deploy **all** instances to the build containing migration 0016, then
   run `DATABASE_URL=... go run ./cmd/migrate up` (expect version 16).
   Do not roll instances one by one while rooms are live — an old instance
   will reject every new-format code a new instance issues, and vice versa.
4. In every room that was live at deploy time, get a fresh code on screen:
   reopen, restart, rotate, or simply wait for the room's next State
   refresh (which reissues a versioned code). Codes printed/photographed
   before the deploy will not scan again — that is intentional (fail
   closed): a previous cycle's code must never revive after reopen/restart.
5. Verify with one synthetic scan per room type: QR scan awards/checks in
   once, duplicate scan of the same code reports already-checked-in, and a
   pre-deploy code (if available) is refused as expired/invalid rather
   than accepted.

## Rollback

- Rolling the binary back without rolling the migration back is safe for
  data (the extra column is ignored by old code) but old-format rejection
  is symmetric: rooms need fresh codes from whichever binary is live.
- Rolling migration 0016 **down** drops `qr_cycle_generation`; re-running
  up re-adds it at generation 1 for all sessions. After any down/up cycle,
  every live room needs a fresh code. Never down/up mid-class to "fix" a
  scanning problem — rotate/restart the room instead (generation bump is
  exactly the reopen/restart path).

## What to expect in logs/support reports

- "Expired/invalid QR" reports immediately after deploy almost always mean
  a pre-cutover code still on screen. Fix: refresh the room code.
- Tokenless login (W-code) check-in is unaffected by generations and
  remains available as the fallback door.
- Generation only ever increases (reopen from closed/cancelled, restart
  with rotation reset); plain rotation keeps the generation and the usual
  current-or-previous rotation tolerance within the cycle.

## Data notes

- Existing and imported sessions start at generation 1 (column default);
  imports insert without naming the column.
- Downgrade resets generations to 1 on re-up; tokens from generation > 1
  become unresolvable (fail closed). No attendance/points data is lost by
  the column drop itself.

# Scan-only student check-in — design contract

Locked by the product owner 2026-12-09 (product-design-mind rounds, same session).
This amends the multi-course pocket spec: check-in proof changes from
logged-in tap while live to scanned the teacher's live QR.

## Decisions

- **SCAN-ONLY** — students check in only by scanning the QR the teacher
  shows. No self-service tap path, in UI or API.
- **B1** — backend deletes the direct path: the POST student classes checkin
  route, handler, and Student.CheckInClass service method. Teacher manual
  check-in (staff recording attendance) is untouched.
- **B2** — can_check_in deleted from service, wire, and TS types. The scan
  action keys off status live and not checked in, data the client has.
- **B3** — scanner failure (denied permission, no camera, non-secure context,
  LINE webview) falls back to the phone's built-in camera on the same
  teacher QR, landing on the existing token flow. Never a direct-tap fallback.
- **C1** — camera action only on live, not-yet-checked-in cards; checked-in
  stays confirmation, not-yet-open stays inert text.
- **C2** — camera icon + label สแกนเพื่อเช็คอิน (not icon-only).
- **C3** — successful decode extracts the token and navigates to the existing
  /checkin/:token flow (identification + scan + success). No parallel path.
- **C5** — identical action on Today card and course-detail live card.
- **R1** — LINE in-app browser assumed a real context; fallback is a
  first-class path, not an error afterthought.
- **R2** — HTTPS is a precondition for exposing the in-app scanner in
  production (secure context required by getUserMedia). Actual production
  state unconfirmed at lock time; until confirmed, OS-camera route carries
  all students.

## Validation

- Route absence proven by the exhaustive route-list test; teacher manual
  check-in keeps its race-test coverage.
- Scanner: token-extraction unit tests (raw token, URL forms, junk);
  component tests for unavailable/denied fallback and cancel.
- Both card surfaces render the scan action on live sessions only.
- Full gates: Go vet + race suite, web tests, typecheck, build.

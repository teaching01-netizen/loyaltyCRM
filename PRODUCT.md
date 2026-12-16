# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

- **Teacher** — standing at the front of a classroom, projecting the room screen, often one-handed. Job: get the rotating QR up in seconds and see who is still missing without reading a dashboard.
- **Coordinator / back-office staff** — at a desk with a keyboard. Job: manage courses, campaigns, students, staff, rewards and the ledger; fulfil redemptions without losing track of failures.
- **Student** — Thai-speaking, on a phone in a corridor or classroom, often inside LINE. Job: check in by scanning the teacher's code, then later spend points and collect a reward.
- **Front-desk staff** — interrupted, queue in front of them. Job: hand over a reward quickly and correctly.

## Product Purpose

A rebuild of the Warwick attendance and rewards system that owns its own data. Staff check students into classes with a rotating QR code, award class points under per-class limits, and fulfil reward redemptions. Success is operational, not engagement: QR on screen in under 6 seconds (p90), expired-code scan failures under 2%, zero points awarded to the wrong student, redemptions delivered within 3 days.

## Positioning

The QR token is the capability: a scan checks a student in with no login, no LINE, and no OAuth round trip, and is idempotent. The room is persistent with honest end states (paused, cycle exhausted, session ended) instead of a code that silently dies after five rotations. Staff can add a manual check-in with a required note, attributed to the staff member — the correction the Warwick admin never offered. The points ledger is append-only: corrections are new signed rows, never edits or deletes.

## Operating Context

- Classroom projector and teacher's phone (room screen, QR, live roster over SSE).
- Back-office desk, second monitor (courses, admin, ledger, redemptions).
- Student's phone in corridor/classroom (QR arrival) and at home (student door by number and phone, points, rewards, bag).
- Front desk with a queue (redemption delivery).
- One Go binary serves the API and the embedded React app on one origin; SSE (not WebSocket) carries room updates and reconnects itself.

## Capabilities and Constraints

Working today (see README.md state table): staff sign-in with argon2id, server sessions, CSRF, login throttle; courses with cycle state and search; persistent room with rotating server-rendered QR, roster, award points with limit and undo-by-correction, absences and manual check-in with note; student check-in by QR link with no login; student sign-in with number and phone, own home with live classes; student rewards redeem cancel bag; append-only ledger with reconciliation and CSV export; rewards and redemption queue with bulk deliver and per-row partial-failure reporting; admin for courses, campaigns, students, staff, roles and enrolments; audit log per act; own-session listing and revocation.

Constraints future work must preserve:

- The QR is server-rendered, pure black on pure white, four-module quiet zone, never rounded or tinted.
- Awarding uses the campaign-as-session-key pairing internally; no component passes those ids directly. Wrong-student awards are the worst recoverable error.
- The W-code is the human identity, always in mono next to the name, never truncated; internal GUIDs never appear in the UI.
- A campaign is a rule, not a screen: it appears only as a property of a class.
- Student identity by number and phone is weaker than a password, acceptable only with rate limiting and an identical answer for wrong number and wrong phone.
- QR presence window (SEC-009, decided 2026-12-13): scan acceptance keeps current-or-previous rotation plus a 10s grace, i.e. a replay window of at most ~4 minutes at the maximum permitted TTL (QR_TTL_SECONDS ceiling lowered from 600s to 120s; default stays 45–60s). Tightening to current-only was rejected: at rotation boundaries it would fail in-flight scans in every class every day, costing a re-scan each time, to shrink a window whose other bounds (HMAC+generation binding, locked recheck at record time, per-wcode/IP throttling, single-award idempotency) already cap the damage at one false attendance mark. Revisit only if attendance ever carries high-stakes consequences.
- Student login risk posture (owner-approved 2026-12-13, SEC-002 closed): 30-day idle, 365-day absolute cap, scan fixed at 30 minutes; at most five remembered devices per student (sixth sign-in evicts the least recently used); phones rest only as keyed HMAC + encrypted copy (no plaintext after migration 0024); every login/identify attempt is recorded without credential values; unknown/wrong/terminated/expired are indistinguishable on the unauthenticated door; a phone change revokes sessions in the same transaction and a blank phone field keeps the current number; students manage their own devices from the bag page (full sign-in only).
- Next parity gap: Excel import and templates. Not yet built; do not claim it.

## Brand Commitments

- Name and mark: Warwick Institute (BrandMark in web/src/shared/ui/student.tsx).
- All surfaces are English-primary (changed 2026-12-09 from the earlier student Thai-only rule; see docs/design/06 section 2.3 note), with school data keeping whatever language the school typed.
- Confirmed direction, refined 2026-12-09 at the owner's request: the locked Native Instrument taste is refined for student-first use across all surfaces. See docs/design/06-taste-refinement-student-first.md.

## Evidence on Hand

- docs/design/ — taste, design system, UI/UX taste, designer decisions, student surface (00-05, plus 06 refinement).
- docs/architecture/ — frontend, backend, database, API, rebuild parity.
- warwick-admin-feature-map.md, warwick-web-client-feature-map.md, warwick-data-model-and-operations.md — observed live Warwick requirements, a specification not an integration target.
- README.md — current working-state table and run/verification commands.
- Absences future work must not fabricate: collection hours/place config for pickup copy, a shipped Looped Thai webfont, dark mode, Excel import.

## Product Principles

1. **Own the record.** Corrections are attributed, append-only entries. History is never rewritten; manual check-ins say who added them.
2. **The scan is enough.** Checking in needs no account. Identity is asked only when spending points, with proof the school already holds.
3. **Teacher time is the budget.** Two taps to a live QR, no typing, no confirmation tax mid-class. Interruption never loses state.
4. **Say the distance, not just the number.** A student who cannot afford a reward is told how many classes away it is (within five), and a bag row says where to pick up, or honestly says to ask at the office.
5. **No silent failure.** A dead QR, a failed bulk delivery, a limit reached: each gets a sentence in place and a way back.

## Accessibility & Inclusion

Established in docs/design/03-ux-taste.md and 04-designer-decisions.md section 5: measured contrast targets, Thai typography rules (leading 1.6, never italic, uppercase or letter-spaced), 44px phone targets, reduced-motion cross-fades instead of slides, status never carried by colour alone. No formal WCAG level has been confirmed with the owner; do not claim one.
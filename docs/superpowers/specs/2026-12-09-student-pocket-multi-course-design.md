# Student pocket, multi-course — design

Date: 2026-12-09 · Status: decisions grilled and locked (§3), awaiting spec review · Method: product-design-mind (8 lenses, decision graph D1–D18)

## 1. Thesis

The pocket Home was designed for a student in **one course**. The backend already supports a student in many — enrolment is many-to-many, each course carries its own cycle, teacher, sessions, and points value — but Home renders all of a student's sessions as one flat, dateless list. The redesign reorganises Home around the two questions a multi-course student actually asks — *"what can I walk into today?"* and *"what is coming in each of my courses?"* — without changing check-in, points, or wallet semantics.

## 2. Evidence (verified in source, 2026-12-09)

- **Domain supports multi-course.** `enrollments` is many-to-many (`db/migrations/0001_init.up.sql`); `Course` carries `StartsOn/EndsOn` cycle, `TeacherName`, `Detail`, `ImageURL` (`internal/domain/entities.go`); each `Session` belongs to one course and carries its course's attendance campaign (points value).
- **Home is a flat list.** `GET /student/me` → `Student.Home` → `Attendance.MyClasses` (`internal/store/attendance.go:265`): sessions joined through enrolments, filtered to `live`/`scheduled` only, ordered live-first then `starts_at`, `limit 50`. No course grouping, no past sessions, no cycle/teacher fields on the wire (`StudentClass` in `web/src/shared/api/types.ts` + `internal/service/student.go` Home).
- **Upcoming rows show clock time only.** `formatThaiTime` in `web/src/routes/student-home.tsx` renders `HH:mm` — no day or date. Adequate for one course; ambiguous for five.
- **Past is invisible.** Because the query filters to live/scheduled, attended and missed sessions vanish immediately; the student has no attendance history anywhere in the pocket.
- **"Classes away" is already arbitrary with >1 course.** `Student.Rewards` (`internal/service/student.go`, Catalogue) derives `perClass` from the token's session campaign, falling back (signed-in) to the **first** `MyClasses` row's points — i.e. whichever class is live/next. `classesAway` caps at 5, else 0. UI copy "อีก N คลาส" appears in `web/src/shared/student-panels.tsx` (signed-in rewards) and `web/src/routes/checkin.tsx` (QR surface).
- **Balance is one per-student wallet** (materialised balance + append-only ledger, see `GLOSSARY.md`). Per-course progress is not wallet separation; nothing in this design splits the wallet.
- **Seed data is single-course** (`cmd/seed/main.go`: one course, 10 sessions, six students) — the flat Home was never exercised against multi-course reality.

**Working assumptions** (owner unconfirmed; design is safe under all of them, revisit if wrong):
- A1 — typical student: 3–5 overlapping courses per term.
- A2 — each course meets weekly at a regular time; dates still matter to students.
- A3 — two of a student's classes can be live simultaneously (rare, possible).
- A4 — different courses may pay different points per attendance.

## 3. Locked decisions (D1–D18)

| # | Decision |
|---|---|
| D1 | Home optimises for **"Now"**: live/today first regardless of course. Home answers *"what can I walk into now?"*, not *"show my portfolio."* |
| D2 | Layered organisation: **Today** section + **by-course** groups. Neither time-only (undifferentiated column) nor course-only (hides today across courses). |
| D3 | One-level course detail page exists — **Phase 2**. Tab bar stays คลาส / รางวัล / กระเป๋า; detail is a push screen under คลาส. |
| D4 | **One wallet** unchanged. Distance-to-reward must be honest under multiple per-course point values. |
| D5 | Student attendance history (attended/missed) lives in the Phase 2 course detail. Home stays future-only. |
| D6 | **Phased.** Phase 1: UI-only regrouping on today's wire. Phase 2: wire additions for detail/history. |
| D7 | Home order: identity header → balance card → Today → by-course groups. |
| D8 | "Today" = client's local calendar day. Today's already-checked-in classes stay visible in Today as done until day end, then drop off. |
| D9 | Per-course group shows next session + up to 2 more upcoming, with inline "ดูทั้งหมดในคอร์สนี้" expander (data already in payload; no new request, no new route in Phase 1). |
| D10 | Phase 1 rewards copy: remove "อีก N คลาส" everywhere it renders (signed-in rewards **and** QR check-in surface); show "ขาดอีก X คะแนน" + progress toward cost. Server fields ignored by UI in Phase 1. |
| D11 | Multiple live classes: stack all live cards, each with its own check-in button. No picker/default. |
| D12 | Upcoming rows show Thai weekday + date + time (e.g. "เสาร์ 13 ธ.ค. · 10:00"); today rows show time only. |
| D13 | Two empty states: (a) enrolled in no courses → existing empty state; (b) has courses, nothing today → no Today section, course groups with "วันนี้ไม่มีคลาส" line. |
| D14 | Phase 2: `GET /student/courses/{courseId}` (own endpoint; `/student/me` shape unchanged) returning course meta (teacher, cycle dates), all sessions (past+future incl. closed/cancelled), and **server-computed** progress. Detail groups Past (attended/missed/cancelled) over Upcoming. No pagination (~10–20 sessions/course/term). |
| D15 | `classes_away`/`per_class_points` **deleted permanently** in Phase 2 (server computation + fields). "ขาดอีก X คะแนน" is the permanent distance language. |
| D16 | Exclusions: no calendar/week view, no push/realtime schedule updates, no parent view, no per-course wallets, no staff-side changes, no student timetable editing. |
| D17 | Validation bar: §6. |
| D18 | Staged authorization: this spec first; implementation authorised separately after review. |

## 4. Experience

### 4.1 Phase 1 — Home regrouped (UI-only)

Wire unchanged: `StudentHome.classes: StudentClass[]` already carries `course_id`, `course_name`, `session_id`, `session_name`, `status`, `starts_at`, `points`, `checked_in`, `points_earned`, `can_check_in`. All Phase 1 behaviour is client-side grouping/ordering of that list. Check-in path, eligibility rule, and optimistic flip are untouched (one rule everywhere — `GLOSSARY.md` Eligibility).

1. **Header + balance card** — unchanged from today.
2. **วันนี้ (Today)** — present only if any class starts today (client-local day) or is live:
   - Live classes first: full `ClassCard`s (D11 stacking; each independently check-in-able).
   - Then today's scheduled classes (not yet live), then today's checked-in classes rendered as done (เช็คอินแล้ว + points earned), ordered by `starts_at`.
   - Checked-in *live* sessions belong here (done style), not in the live-action stack.
3. **By-course groups** — courses ordered by their next upcoming session. Each group: course name header, then up to 3 upcoming sessions (D9), each row: session name, Thai weekday+date+time (D12), points. Live/today sessions already shown in Today are **not duplicated** here (a session renders in exactly one place; Today wins). Expander reveals the course's remaining upcoming sessions currently loaded.
   - Null `starts_at` scheduled sessions: inside their course group, ordered by `seq`, no date text. (Wire has no `seq` today — Phase 1 falls back to payload order within the group; noting as known Phase 1 ceiling, Phase 2 detail/wire can add `seq`.)
4. **Empty states** per D13.

Rewards (both signed-in panels and QR surface): near-reward line becomes points-missing + progress bar; `classes_away > 0` branches removed from UI. No other rewards/bag behaviour changes.

### 4.2 Phase 2 — Course detail + honest history (wire + UI)

New route under คลาส: `GET /student/courses/{courseId}` (student capability required; course the student is **not enrolled in → 404**).

Response concept (final shape fixed at plan time):
- `course`: id, name, teacher name, cycle `starts_on`/`ends_on`, detail/image when present.
- `sessions`: every session of the course — `seq`, name, `starts_at`/`ends_at`, status incl. closed/cancelled, `checked_in`, `points_earned`, `points`, `can_check_in` (same eligibility rule).
- `progress` (server-computed, one definition): attended count (check-ins in this course), sessions held (started at or before now, excluding cancelled), points earned in this course, upcoming count. Client renders, never recounts.

Detail screen: course header (name, teacher, cycle, progress summary), live-session check-in CTA when one is live in this course (same mutation as Home), Past list (attended ✓ / missed / cancelled, most recent first), Upcoming list (chronological, D12 dates).

Phase 2 also deletes `per_class_points`/`classes_away` computation and fields (D15) and updates API types/tests/fixtures accordingly.

Home payload (`/student/me`) shape and `limit 50` are **not** changed by this design. Known ceiling: a student with >50 future live+scheduled sessions sees later courses truncated on Home in Phase 1/2; the detail endpoint is per-course and unaffected. Mitigation is a Phase 2 plan decision (raise limit vs. server-grouped courses in Home) — recorded as risk R2, not silently fixed here.

## 5. Risks and rivals

- **R1 — Over-building for one-course reality.** If typical enrolment is 2 courses (A1 wrong), Today+grouping still works; the cost is Phase 2 detail earning its keep mainly via history (D5), which is valuable at any enrolment ≥1. Rival considered: fix dates only, keep flat list. Rejected: flat list with 5 courses is a 40-row scroll with no today-anchor; D1/D2 cost little in Phase 1 (pure regrouping).
- **R2 — `limit 50` truncation** (above). Silent data loss in grouping is the failure mode; fixture in §6 includes counts that would expose ordering bugs near the cap, but real truncation needs enrolment data staff can check. Decision deferred to Phase 2 plan with that data.
- **R3 — Client-local "today" vs server eligibility.** Eligibility (`can_check_in`) remains server-decided (status + cap rule); client-local day only affects *grouping*, never ability. A student travelling across timezones sees odd grouping, never wrong check-in rights.
- **R4 — Duplicate rendering** between Today and course groups. Rule: one session, one place (Today wins). Test-covered (§6).

## 6. Validation (D17)

Fixture: seeded/test student in **3 courses** — A live today (10 pts), B scheduled later today (20 pts, different value proving D4/D10), C next week; one session already checked in today; one null-`starts_at` scheduled session; one course with nothing today. (Extend `cmd/seed` or test fixtures; seed change is Phase 1 work, flagged here.)

- **Web scenario tests** (Vitest, on existing harness): Today order = live → today-upcoming → today-done; course grouping + expander; no session rendered twice; two live classes both check-in-able; points-missing copy with `classes_away` populated in fixture (ignored); D13(a) and D13(b) empty states; null-time session placement.
- **Phase 2 Go tests**: detail endpoint attended/missed/cancelled classification, server progress counts, non-enrolled course → 404, capability required.
- **Gates**: `npm run typecheck`, `npm test`, `npm run build` green; Go `vet`+`test` green (Phase 1: expected untouched).
- **Live preview**: browser walkthrough on seeded multi-course data — check in from a Today card among three courses, expand a course group, redeem flow still points-true.

## 7. Authorized roadmap

1. **This spec** (D18 gate) → your review.
2. Phase 1 plan (files: `web/src/routes/student-home.tsx`, `web/src/shared/student-panels.tsx`, `web/src/routes/checkin.tsx` rewards line, tests/fixtures, seed fixture) → implementation on your separate go-ahead.
3. Phase 2 as its own spec amendment or plan (endpoint, detail route, field deletion, R2 decision) → separate go-ahead.

Out of scope entirely: D16 exclusions.

# Student Home, course-first — design (v2)

Date: 2026-12-11 · Status: IMPLEMENTED then superseded 2026-12-11 by 2026-12-11-student-home-minimal-list-design.md (v3: no start times exist in the data, so no clock-based layout) — server aggregate stands, hero/strip/timeline do not · Supersedes parts of the 2026-12-11 high-end motion spec (its D2 wallet-hero, D4 Today timeline, and C5 TimelineRow); everything else there (motion budget, press feedback, tab pill, tokens, gates) stands.

## 1. Thesis

The wallet hero shipped this morning optimised Home for the *spending* visit. The student's everyday visit is about their courses: *what's next, how am I doing in each course, when does each meet, what did I miss and what's left.* Points are the means; courses are the student's life. Home v2 inverts the hierarchy: **Up Next is the hero, My Courses is the body, the wallet is a slim strip.**

## 2. Evidence (verified in source, 2026-12-11)

- **The course page already knows the rich answers.** `StudentCourseDetail` carries teacher, cycle dates, and server-counted `progress {attended, held, points_earned, upcoming}` (`internal/service/student.go` CourseDetail, progress rules at its `:175` — held = live/closed/past-start, cancelled counts as neither). Home shows none of it: `StudentHome` is `{student, classes[]}` (`web/src/shared/api/types.ts:426`), and each course row renders only a `nextLine()` string.
- **Past sessions are not on Home at all.** `MyClasses` (`internal/store/attendance.go:273`) filters `status in ('live','scheduled')`. Attended/held/missed cannot be derived client-side, honestly or otherwise.
- **Live remains unknowable in time** (teacher-opened status, 20s poll — v1 spec §2). Unchanged: nothing structural may depend on `live`.
- **One-wallet is locked** (product principles): per-course *earnings* may display; balances never split per course.

## 3. Locked decisions (owner approved 2026-12-11)

| # | Decision |
|---|---|
| D1 | **Swap hierarchy.** Up Next (next session by schedule) is the dark hero. Wallet demotes to a slim strip: balance, distance-to-nearest-reward (segmented by class, ≤10-class rule unchanged), Redeem. The Home top-bar pill suppression from the polish pass **stays** — the strip is the balance on Home, so nothing duplicates. |
| D2 | **Merge Today away.** No Today timeline section. The next session appears once, in Up Next. Other sessions today get one quiet line under Up Next ("+1 more today: English 15:00"). Remaining today/upcoming sessions live on their course cards' Next line and the course page. |
| D3 | **Server aggregates per-course summaries** in the Home payload (one query). No client N+1 prefetch of course details; no client-derived attended counts. |
| D4 | **Attendance dots** on course cards when the cycle has ≤20 countable sessions; progress bar + count text above that. Dots: attended = filled ink, missed = hollow with centre dot (muted), upcoming = empty ring, next upcoming = teal ring, live = teal filled. Cancelled sessions get no dot (meeting never happens — same rule as CourseDetail progress). Dots are `aria-hidden`; the adjacent count text carries the meaning. |
| D5 | **Scan placement is contextual, presence unconditional.** Exactly one Scan on Home always (v1 D3 stands): inside Up Next when that session is today-or-live and unchecked; otherwise a full-width button in/under the wallet strip. Server validates the token either way. Placement depends on *schedule* (knowable), never on `live` alone. |
| D6 | **Ordering is by next session**, earliest first, courses with no upcoming last (name order), ended courses receded (secondary text). Client-side sort from the payload's `next` fields; server order is not trusted for display. |

## 4. Layout (final)

1. Greeting + date (unchanged from v1).
2. **Wallet strip** (slim, dark `rail`): balance 20px mono + "points" · segmented/linear progress + distance line · Redeem link. Scan button here *only* when Up Next doesn't carry it (D5).
3. **Up Next hero** (dark `rail`, `rounded-3xl`, rise-in on first mount): eyebrow "Up next", course name 24px semibold, session name · relative day/time (Today 13:00 / Tomorrow 10:00 / Thu 11 Dec 10:00) · +points · teacher if known. Live dot + "Live" word only if a fresh poll says so (decoration). Scan button per D5. More-today line if applicable. **Absent entirely** when every session is checked-in or none exist — the strip then sits directly above My Courses; no placeholder card.
4. **Pickup row** if awaiting > 0 (unchanged logic: below the heroes, above My Courses — it is not part of the course story).
5. **My Courses**: heading + one card per course (surface, border, press states from v1 C2). Card:
   - Line 1: course name 17px medium (truncate) + chevron.
   - Line 2: teacher · cycle ("Oct – Dec 2026", abbreviated) in 15px secondary; parts omitted when unknown.
   - Line 3: attendance dots (D4) + "3 of 10 attended · 30 pts from this course" (15px; points always shown, 0 is information).
   - Line 4: "Next: Thu 10:00 · Attendance 4 · +10 pts" or "No upcoming classes".
   Whole card links to `/student/courses/:id` (existing route + prefetch on pointer-down).
6. Tab bar (unchanged).

Empty states unchanged from v1 except: no courses at all keeps the CalendarSpot block; courses exist but none upcoming anywhere → no Up Next card, cards show "No upcoming classes", no invented hero.

## 5. API spec — `GET /student/me` gains `courses`

`StudentHome = { student, classes, courses: HomeCourse[] }` (`classes` stays this phase for compatibility; the Home page stops reading it — removal is a follow-up if nothing else consumes it).

```ts
type HomeCourse = {
  course_id: number
  course_name: string
  teacher_name: string            // '' when unassigned
  starts_on: string               // ISO date
  ends_on: string
  attended: number
  held: number
  upcoming: number
  points_earned: number           // from this course (origin='class', this course's sessions)
  attendance: { seq: number; state: 'attended' | 'missed' | 'upcoming' | 'live' }[]
  next: { session_id, session_name, starts_at?, points, status, checked_in } | null
}
```

Semantics mirror CourseDetail exactly (one counting rule, every screen agrees):
- Held/upcoming classification reuses CourseDetail's rule (live/closed/past-start = held; cancelled = neither, no dot). **Implementation must factor one shared helper** in `student.go` used by both CourseDetail and Home aggregation — two copies of this rule will drift.
- `attendance` in seq order, cancelled excluded; `live` state for the live session.
- `next` = earliest session with `starts_at` in the future or status `live`, regardless of check-in (a checked-in live session is still "current"); the client prefers unchecked when selecting Up Next. State both clearly in code comments.
- Points earned per course: sum of ledger `origin='class'` rows for the student's sessions in that course (the lateral sum MyClasses already computes per session, aggregated).

Server files: `internal/store/attendance.go` (one `HomeCourseSummaries(studentID)` query: enrolled courses × sessions with checkin + earned-points lateral, teacher join as in `courses.go` Course query; no per-course loop queries), `internal/service/student.go` (`HomeCourse` types + aggregation + shared classify helper; `Home` gains `Courses`), `internal/httpapi/wire.go` (`homeCourseRow` + `toHome` mapping). No schema change, no migration.

Payload bound: 5 courses × ≤30 sessions ≈ 150 small attendance rows for a typical term — acceptable beside the existing 200-row classes cap; the >20 dots fallback is a *render* rule, payload still carries states.

## 6. Client spec

- `web/src/shared/api/types.ts`: `StudentHomeCourse` type; `StudentHome.courses`.
- `web/src/routes/student-home.tsx`: wallet strip (extract from current hero; keep `WalletProgress` logic + ≤10-class segmentation), `UpNextCard`, `CourseCard` + `AttendanceDots` in this file. Greeting, pickup row, scanner wiring, prefetch unchanged.
- `web/src/shared/session-card.tsx`: **delete `TimelineRow` + `PresenceMark`** (added in v1, no other consumer; dead exports violate the no-orphan rule). `SessionCard` (course page) untouched.
- `web/src/shared/ui/student.tsx`, `router.tsx`: no change (top-bar suppression stays).
- Motion: v1 budget stands. Dots render final state instantly (history doesn't replay — same principle as PresenceMark). Up Next rise-in first mount only.

## 7. Acceptance

Server (Go tests, following existing student service test patterns):
1. Home courses aggregate: attended/held/upcoming counts match CourseDetail for the same fixture course; cancelled excluded from counts and dots.
2. `points_earned` per course sums only that course's class ledger rows.
3. `next` is the earliest future-or-live session; null when none; `attendance` states correct in seq order including a `live` state.
4. Wire shape: `courses` present with snake_case fields; existing `classes` unchanged.

Client (vitest, updated student-home suite):
5. Exactly one Scan button in every state — inside Up Next when next is today/live+unchecked, else in the strip. (Both branches tested.)
6. Up Next absent when all sessions checked-in/none; more-today line counts correctly (excludes the Up Next session itself).
7. Course cards ordered by next session; ended/no-upcoming course last with "No upcoming classes".
8. Dots: count equals countable sessions; >20 renders bar + count instead; dots `aria-hidden`, count text present ("3 of 10 attended").
9. Wallet strip: balance, distance copy, Redeem link; segmented ≤10 rule as v1.
10. Full suite + typecheck + `npm run build` bundle gate green (no new imports beyond existing chunks).

Visual QA (seeded preview): Payton home (Up Next = live Attendance 1, strip above it, course card with 10 dots), a 0-balance student (distance copy fallback), course card tap-through. Segmented wallet progress remains unreachable with seed pricing (test-covered in v1); course attendance dots *are* reachable (10-session cycle) and must be screenshot-verified.

## 8. File-by-file order

| Phase | Files | Change |
|---|---|---|
| 1 (server) | `internal/store/attendance.go`, `internal/service/student.go`, `internal/httpapi/wire.go` + tests | Home courses aggregate |
| 2 (client) | `web/src/shared/api/types.ts`, `web/src/routes/student-home.tsx`, `web/src/shared/session-card.tsx`, tests | Course-first layout |
| 3 (verify) | preview screenshots per §7 | visual QA |

## 9. References

- This repo: `docs/superpowers/specs/2026-12-11-student-home-high-end-motion-design.md` (v1; motion/tokens/gates stand), `docs/design/05-student-surface.md` §4 (distance-in-classes), `docs/design/06` §2.1 (one loud thing — now Up Next, not the wallet).
- No external reference needed this round: the course page's own progress card is the pattern being promoted to Home.
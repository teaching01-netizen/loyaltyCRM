# 06 What Is Still Missing

An audit of [05-rebuild-parity.md](05-rebuild-parity.md) against the code, run
after phase 5. Two kinds of gap are recorded: **unbuilt** (in the plan, no code)
and **wrong** (code exists and misbehaves).

## 1. Wrong: built and broken

| # | Defect | Evidence | Fix |
|---|---|---|---|
| D1 | **A terminated student could still check in.** The roster hides `is_active = false`, but the scan path only checked enrolment | `service/attendance.go` read `students.ByWCode` then `IsEnrolled`. No `IsActive` check | **Fixed and verified.** A scan now returns 403 and writes no row: confirmed against the local database with a terminated, enrolled student, count of check-ins 0. The refusal has its own `STUDENT_TERMINATED` code, because telling a terminated student "not enrolled" is a small lie |
| D2 | **Student redemption was unreachable** | The service wrote the redemption and its spend row, and no route called it | **Fixed.** `POST /checkin/{token}/redeem` and `DELETE /checkin/{token}/redemptions/{id}`, gated by a student session. Verified: redeem 201, second redeem 409, cancel refunds by correcting the exact spend row, reconciliation 0 |
| D3 | **`audit_log` was never written or read** | The table held 0 rows and no Go file mentioned it | **Fixed for 11 of 25 declared acts.** A row is written for: class award and correction (inside their transaction), campaign award, manual check-in and its removal, deliver, reject, redeem, cancel and role edit. **Not recorded, though the constant exists: course create, update and archive; campaign create and update; student create, update, terminate and reactivate; staff create, active and role; reward create and update; absence note; import.** Termination and a role change are the two worth doing next, because both change who can do what. `GET /audit` reads it behind the administrator permission. Verified: `campaign.award` and `role.update` rows appear with the actor's name. Deliver, reject, redeem and cancel are recorded too, and a student's own act is written with a null actor because it has no staff actor |
| D4 | **No concurrency test for the award limit**, which 02-backend.md calls not optional | `internal/domain` tests the pure rules; `internal/store`, `internal/service` and `internal/httpapi` have no tests | **Fixed and proven.** `internal/service/award_race_test.go` races 16 goroutines over 20 fresh fixtures against the real database. Mutation check: removing the balance row lock makes the test fail at round 1 (16 awards against a limit of one); restoring it passes |
| D5 | **`origin = 'campaign'` was never written**, and the one-per-campaign index was unconditional | No campaign award path existed. Migration 0002 applied `unique (student_id, campaign_id)` to every campaign, so a campaign with limit three could never award twice | **Fixed.** `POST /campaigns/{id}/awards` writes `origin = 'campaign'` under the balance lock. Migration 0006 records the campaign's limit on each ledger row and scopes the index to `campaign_limit = 1`, so the index guards only the limit-of-one case and the lock guards the rest. Verified: limit three awards exactly three under race; the index refuses a second row at limit one |


## 2. Unbuilt: planned, no code

### Excel import and export (the largest piece)

| # | Plan reference | Missing | Note |
|---|---|---|---|
| A1 | 05 §Courses: `POST /courses/{id}/enrollments` import; 05 §Students: `POST /imports/students` with per-row error reporting | No import endpoint at all, no reader, no `import_batches` writer. The table exists and is empty | Needs one XLSX reader. `xuri/excelize` is the obvious pick and is not a dependency yet. Per-row failures go into `import_batches.failures` as jsonb, and the response is the same shape |
| A2 | 05 §Campaigns: Excel import for campaigns | Same | Reuses A1's reader |
| A3 | Every Warwick list has a Template button | No `GET /templates/{students,enrollment,course,campaign}.xlsx` | A header row and two example rows. Cheap once A1 exists |
| A4 | 05 §Courses: the course edit form's 1920x1280 image | `image_url` is a text field. No upload endpoint, no storage | Needs one decision first: object storage, or bytes in Postgres. Do not build it before that decision |

### Campaign awards (the "Give Points" page)

| # | Plan reference | Missing | Note |
|---|---|---|---|
| A5 | 05 §Campaigns: `POST /campaigns/{id}/awards` with a list of student IDs, `origin = 'campaign'` | Nothing. Only the class award path exists | Same row lock and same limit check, with `campaign_id` and no session. The partial unique index `points_ledger_one_per_campaign` was built for exactly this and currently guards nothing |
| A6 | Session list, `This week`, a date on each class | `attendance_sessions.starts_at` is never filled by the admin course form | The form asks for a class count, not dates. Either derive dates from the cycle window, or ask for them |
| A7 | 05 §Courses: `Other[]` campaigns on the course form, `purpose = 'other'` | The form offers enrolment and attendance only | `course_campaigns` already carries `'other'` |

### Security and audit surfaces

| # | Plan reference | Missing | Note |
|---|---|---|---|
| A8 | 05 §Security: "3 roles, 10 checkboxes, editable" | **Built.** `GET /roles`, `PUT /roles/{id}` and a screen at `/admin/roles` with the ten checkboxes | An unknown flag is a 422, and the Administrator role cannot drop its own role permission, or nobody could grant it again. Verified: both refusals return 422 |
| A9 | 05 §Security: "a session list a user can revoke" | **Built, with a screen at `/account`.** The current session cannot be ended there, and End asks first and names the browser | Verified in the browser: the confirm opens, and Cancel leaves both sessions |
| A10 | 03 §4.1: the app shows `audit_log` nowhere | No audit screen | Worth one read-only list per entity, once D3 writes rows |

### Student surface

| # | Plan reference | Missing | Note |
|---|---|---|---|
| A11 | 05 §Student: catalogue of courses and rewards on the public route | **Built.** `/checkin/:token` has three views: Check in, Rewards, My bag, on a student session |
| A12 | 05 §Student: `DELETE /redemptions/{id}` while `awaiting` | **Built.** Cancel refunds the points by correcting the spend row |
| A13 | 05 §Student: "phone numbers matched against the student record" | The scan takes only a W-code. No phone check | Deliberate for now: one field, one tap. Recorded so it is not mistaken for an oversight |

### Smaller omissions

| # | Missing | Note |
|---|---|---|
| A14 | CSV export of a student's ledger | **Built.** `GET /students/{id}/ledger.csv`, linked beside the ledger's month control |
| A15 | The `Continue: last room` row that 05 §Access calls the only arrival affordance | Nothing stores which room a person last opened. One `user_prefs` row or one cookie |
| A16 | Course archive is `PATCH /courses/{id}`, which 05 lists as `PATCH`; there is no explicit `archive` action in the plan | Fine as built, recorded so the difference is visible |
| A17 | Reward image upload | Same decision as A4 |
| A18 | Import log screen | Depends on A1 |
| A19 | `specify_course` campaigns: campaigns attached to chosen courses rather than to a class | The enum exists, no UI creates one. Lowest value of the set |

## 3. Correctly absent, and why

| Not built | Why it is right |
|---|---|
| Dark mode | 00 §Would change the direction: reserved, not needed for a lit projector or LINE's white view |
| Density switch | 00 §Moves: a settings panel that must be set before the tool works is a design failure |
| Bulk award | 01 §What is not in the API: an award is one student at a time, because the teacher looks at each row |
| Rich-text reward description | 05 §What we drop: attack surface for a 20 word blurb |
| LINE sign-in | 05 §What we drop: the QR token is the capability |
| DataTables paging, Select2 ajax comboboxes | 05 §What we drop |
| GraphQL, WebSocket, queue, Redis | Architecture README §What we deliberately do not build |

## 4. Order to build next

Ranked by value per unit of risk, not by size.

| Order | Item | Why here |
|---|---|---|
| 1 | ~~D1~~ terminated student could check in | **Done.** The roster and the API now agree |
| 2 | **D4** the award-limit concurrency test | The one rule the Warwick documents call a trap, currently unproven. This is the highest-value item left |
| 3 | **D3** the 14 unwired audit acts | Termination, reactivation, a staff role change and every create and edit are still unattributed, and it cannot be backfilled |
| 4 | **A1, A2, A3** Excel import and templates | The largest remaining parity gap. Every Warwick list has a Template and an Import button, and this rebuild has neither |
| 5 | **A8** role editing | Low effort, and the only admin screen with no write path |
| 6 | **A5** campaign awards | Completes the ledger's three origins, which is the design's central claim |
| 7 | ~~D2, A11, A12~~ student surface | **Done.** Student sessions, catalogue, redeem, cancel, my bag |
| 8 | **A9** session list and revoke | Nice to have, small |
| 9 | **A4, A17** image upload | Blocked on one infrastructure decision |
| 10 | **A6, A7, A13 to A19** | Small, and each is worth doing only with the surface it belongs to |

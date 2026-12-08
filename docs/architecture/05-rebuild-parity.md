# 05 Rebuild Parity

We are rebuilding the Warwick system here, not integrating with it. This document is the scope: every surface the three Warwick documents describe, what happens to it, and in which phase.

The Warwick documents stop being an integration target and become the **requirements specification**: feature inventory, business rules, field names, and the traps.

## 1. Surface by surface

### Access and shell

| Warwick | Rebuild | Phase |
|---|---|---|
| `/admin/` email + password, ASP.NET session cookie | `POST /auth/login`, argon2id, server session table, `HttpOnly` cookie plus CSRF | 1 |
| `/admin/Home` branding splash, no content | Gone. `/courses` is home. The only arrival affordance is a `Continue` row for the last room opened | 1 |
| Sidebar: Home, Class Attendance, Courses, Campaigns, Student Profile, Reward group, Security group | Two destinations: `Courses`, `Rewards`. Security lives under a settings menu on the user's own menu, not in the main nav | 1 |
| Role-driven menu visibility, 10 fixed permission flags | Same 10 flags, same role model, stored as `roles.permissions text[]`. The nav is filtered by them, and the API enforces them independently | 1 (read), 6 (edit) |

### Class attendance

| Warwick | Rebuild | Phase |
|---|---|---|
| Course selector with search, 53 rows, DataTables paging | `Courses` list, no pagination, server-side search, `live_session_id` so `Open room` is one tap | 1 |
| Session list (`/ClassAttendance/Detail?id=`) | A disclosure under the course row. Not a route | 1 |
| Session check-in roster, DataTables server-side | `GET /sessions/{id}` returns session, QR state and roster in one payload | 1 |
| `GetQRCode` returns `{qrUrl, qrTime}`, modal rotates, self-closes after 5 | Persistent room. Server-issued rotations, SSE push, three honest end states, explicit restart after the 5th rotation | 2 |
| `AddParticipationPoint` with a `window.prompt` | Award sheet with stepper, live limit, optimistic write and 4 second undo | 3 |
| No manual check-in | `POST /sessions/{id}/checkins/manual` with a required note and the staff name on the row | 4 |
| No absence view at all | `GET /sessions/{id}/absences` plus CSV export | 4 |

### Courses

| Warwick | Rebuild | Phase |
|---|---|---|
| List with Select2 filters, status multi-select, DataTables | List with one search field. Filters appear when a list is large enough to need them | 1 |
| Create / Edit with 11 fields including image upload and three campaign multi-selects | Same fields, one form, with the campaign association expressed as `course_campaigns` and attendance sessions generated from a class count | 5 |
| Active/Inactive inline toggle | `PATCH /courses/{id}` with `is_active` | 5 |
| Enrollment page: add student, Excel import, template download | `POST /courses/{id}/enrollments`, `POST /imports/enrollments` (Excel), `GET /templates/enrollment.xlsx` | 5 |
| Delete | Archive (`is_active = false`). A course with a ledger row is never deleted, because the ledger's foreign keys are the audit trail | 5 |

### Campaigns

| Warwick | Rebuild | Phase |
|---|---|---|
| List, 216 rows, type filter, DataTables | List, filtered by kind, in the admin settings area. Not a main nav item: a campaign is a rule, and staff meet it through a course | 5 |
| Create / Edit: name, type, points, limit, active | Same, plus `kind` validated against the four values | 5 |
| Give Points page: search student, add, import, 509 recipients | `POST /campaigns/{id}/awards` accepting a list of student IDs. Same append-only ledger, `origin = 'campaign'` | 5 |
| Delete | Deactivate. A campaign referenced by the ledger cannot be deleted | 5 |

### Students

| Warwick | Rebuild | Phase |
|---|---|---|
| List 2,695 with status filter | Search only. 2,695 rows is a report, not a screen. `GET /students?q=` returns 20 | 1 |
| Edit: names, nickname, phone, parent phone, school | Same, plus a real `wcode` format constraint | 5 |
| Terminate with confirmation | `POST /students/{id}/terminate`, sets `is_active`, `terminated_at`, `expires_at`, writes an audit row | 5 |
| Excel import with template | `POST /imports/students` with per-row error reporting | 5 |

### Points

| Warwick | Rebuild | Phase |
|---|---|---|
| Balance list, 2,695 rows | A student's balance is on their ledger page. There is no all-students balance table | 3 |
| Points Movement with filters and export | `GET /students/{id}/ledger?month=`, plus CSV | 3 |
| Points Adjustment: 124 batches, reason + signed points | `POST /students/{id}/adjustments` with a required reason, `origin = 'adjustment'` | 3 |
| Three unrelated award paths | One ledger, three origins (`class`, `campaign`, `adjustment`), the origin visible on every row | 3 |

### Rewards and redemption

| Warwick | Rebuild | Phase |
|---|---|---|
| Reward list, 44 rows, rich-text description, image | List with images, description as plain text (a rich-text editor for a 20 word blurb is not worth its attack surface) | 5 |
| Reward create/edit with ordering and validity window | Same, with `state` computed server-side | 5 |
| Redemption queue, 4,284 rows, Export/Deliver/Reject, SelectAll | Cursor paginated, oldest first, age in the row, bulk deliver with partial-failure reporting, reject requiring a reason | 4 |
| Statuses 1/2/3 (Redeemed/Rejected/Delivered) | `awaiting / delivered / rejected / cancelled`. The names say what they mean | 4 |
| No student-facing redemption cancellation | `DELETE /redemptions/{id}` while `awaiting` | 6 |

### Security

| Warwick | Rebuild | Phase |
|---|---|---|
| Role & Permission: 3 roles, 10 checkboxes | `roles` table with `permissions text[]`, same 10 flags, editable | 6 |
| Administrator: 86 accounts, role assignment | `users` list, invite, role assignment, deactivate | 6 |
| Audit fields (`CREATE_BY`, `UPDATE_BY`) scattered per table | One `audit_log` written by the service with intent, plus the actor on every ledger and redemption row | 1 |
| Single session per account, `ErrAuthConflict` | Multiple sessions per account, and a session list a user can revoke | 1 |

### Student surface

| Warwick | Rebuild | Phase |
|---|---|---|
| Angular 8 SPA, LINE OAuth, client secret in the bundle | **Built.** React route `/checkin/:token`, public: the QR token is the capability, so no login is required | 6 |
| Token in `localStorage`, AES with a key in the bundle | **Built.** The token is a URL segment and the identity is a student session cookie, `HttpOnly`: a fixed 30-minute scan capability, or a login remembered for 180 days and renewed on use. At rest only its SHA-256 | 6 |
| Join form: W-code plus two phone numbers | **Partly.** The W-code is proved once against the class. The phone numbers are a deliberate omission, recorded as A13 | 6 |
| Catalogue: courses, rewards, my bag, points history | **Built.** `GET /checkin/{token}/rewards`, `GET /me`, `POST /redeem`, `DELETE /redemptions/{id}` | 6 |
| Invalid token returns HTTP 500 with a .NET stack trace | **Built.** `410 QR_EXPIRED` and `409 SESSION_CLOSED`, each with a sentence a student can act on | 6 |

## 2. What we keep exactly

These are the rules the Warwick documents document and that a rebuild must not get wrong:

1. **Campaign-as-session-key.** An award is keyed to the attendance campaign plus the course, never the session row alone. In the rebuild the session row carries both, so a caller cannot pass the wrong pair.
2. **Append-only points.** Corrections are new signed rows. Never an update, never a delete.
3. **`Limit` semantics.** `null` means unlimited. A limit of 1 is enforced by a partial unique index; larger limits by a row lock.
4. **Per-class participation cap.** `courses.limit_participation_points`, blank meaning unlimited.
5. **W-code as the human identity.** `W` plus six digits, unique, adjacent to the name wherever it is shown.
6. **Redemption point snapshot.** The price at redemption time is stored, not joined.
7. **Reject requires a reason.** A database constraint, not a UI nicety.
8. **Publication is a filter.** A course or reward can exist and be inactive; the student surface only ever sees the active set.

## 3. What we drop, and why

| Dropped | Why |
|---|---|
| DataTables server-side paging on 53 rows | A delay for no benefit at this scale |
| Select2 AJAX comboboxes | A search field with 200ms debounce does the same job with one endpoint |
| Excel template downloads for courses and campaigns | Keep the import, drop the ceremony: the endpoint accepts a header row and reports per-row errors |
| Rich-text editor for reward descriptions | Attack surface for a 20 word blurb |
| A separate session list page | A disclosure on the course row |
| The branding splash home page | It answers no question a teacher has |
| Single-session enforcement | Our own constraint to design, and multiple sessions is the right answer |
| LINE as the only student identity | Optional later; the QR token is the capability |

## 4. Phases

| Phase | Ships | Tables touched |
|---|---|---|
| 1 | Auth, shell, courses, sessions, room read-only | roles, users, auth_sessions, students, courses, campaigns, enrollments, attendance_sessions |
| 2 | Live room: QR rotation, SSE, public check-in | qr_rotations, checkins |
| 3 | Awards with undo, ledger, adjustments | points_ledger, point_balances |
| 4 | Absences, manual check-in, redemption queue | absence_notes, redemptions |
| 5 | Admin CRUD: courses, campaigns, students, rewards, imports | all, plus import_batches |
| 6 | Student surface, roles and admin management | 0007_student_sessions, 0008_redemption_link, 0009_student_session_v2, 0010_checkin_source_login, roles, audit_log (still unwritten) |

The schema in [03-database.md](03-database.md) already covers all six phases, so no phase requires a destructive migration.

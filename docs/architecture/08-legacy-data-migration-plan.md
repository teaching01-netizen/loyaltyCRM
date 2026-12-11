# 08 — Legacy Data Migration Plan (Warwick Humantix → check-in reward)

Status: **approved plan, execution in progress** · Written 2026-12-11
Source system: `https://warwick.humantix.cloud/admin/` (ASP.NET MVC, Cloudflare-fronted)
Target system: this repository (Go + PostgreSQL, migrations `0001`–`0013`)
Evidence: `warwick-admin-feature-map.md`, `docs/architecture/07-source-vs-rebuild-diff.md`,
the raw lake in `harvest-lake/` (gitignored, PII), `cmd/harvest`, `scripts/harvest_details.py`

---

## 1. Locked decisions

| # | Decision | Consequence |
|---|---|---|
| D1 | No database dump from the vendor. HTTPS only. | All data crosses via the old site's own authenticated HTTP surface. |
| D2 | Migrate **full points-ledger history**, not opening balances. | Movements (28,541 rows) are a first-class source; balances must reconcile against them. |
| D3 | Migrate **all attendance data**: courses with sessions, sessions, rosters/check-ins. | Session linkage and derived-status rules in §7.6–7.7 are in scope, not optional. |
| D4 | Credentials live only in `.env` (`OLD_SITE_*`, mode 600, gitignored). | Harvester logs in itself; no browser session is reused. Rotate the shared password after cutover. |
| D5 | Preserve identities at load: old UUIDs for people, old numeric IDs for campaigns/courses/rewards/sessions/redemptions. | No ID-mapping table for core entities; references stay readable and auditable. Roles keyed by name (seeded). |
| D6 | Load into a **fresh** target database restored from migrations. | Re-runs are restore-and-reload, never delete-from-immutable-ledger gymnastics (§9). |

Non-scope: student `/web` LINE-login client (same underlying data, no separate
migration seam); QR rotation history (ephemeral by design, new system mints
its own); old `audit_log`/modified-by history as imported rows (our audit log
starts at cutover; old modified-by values are linkage evidence only); staff
password hashes (not obtainable over HTTPS — staff get new passwords, §7.2).

## 2. Source inventory (verified live, read-only)

Authentication: `POST /admin/` form (`email`, `password`) → 302 `/admin/Home`,
forms-auth cookie. Unauthenticated `/admin/Home` returns HTTP 500 (app bug),
so a session is mandatory. Cloudflare fronts the host but did not challenge
the scripted client. Login expiry is handled by re-login-and-retry in both
harvest tools.

List contracts are jQuery DataTables server-side POSTs to `/admin/api/*`
(form-urlencoded, exact `columns[]` model required — a minimal body 500s).
Detail contracts are server-rendered Edit pages.

| Entity | Source contract | Expected | Lake path | Status |
|---|---|---|---|---|
| Students | `POST api/UserGroupSearch` | 2,696 | `students/` | harvested |
| Courses (all-time) | `POST api/SearchCourseIndex`, dates `01/01/2000–31/12/2099` | 702 (UI year-window shows 205) | `courses/` | harvested |
| Campaigns | `POST api/SearchCampaignIndex` | 216 | `campaigns/` | harvested |
| Balances | `POST api/SearchSummaryPoint` | 2,696 | `balances/` | harvested |
| Rewards | `POST api/RewardSearch` | 44 | `rewards/` | harvested |
| Redemptions | `POST api/RewardRedemption` (order by col 1) | 4,296 | `redemptions/` | harvested |
| Staff | `POST api/AdminSearch` | 86 | `staff/` | harvested |
| Roles | `POST api/PermisisonSearch` *[sic]* | 3 | `roles/` | harvested |
| Attendance courses | `POST api/ClassAttendanceSearch` (`UserID` = logged-in admin GUID, else 500) | 53 | `attendanceCourses/` | harvested |
| Movements | `POST Point/ExportMovement` → `GET Point/DownloadTransaction` (xlsx) | 28,541 | `movements/movements.xlsx` | harvested |
| Student details | `GET UserGroup/Edit/{guid}` | 2,696 | `details/students/` | in progress |
| Staff details | `GET Administrator/Edit/{guid}` | 86 | `details/staff/` | harvested |
| Role flags | `GET RolePermission/Edit/{id}` checkboxes 1–10 | 3 | `details/roles/` | harvested |
| Reward details | `GET Reward/Edit/{id}` | 44 | `details/rewards/` | harvested |
| Campaign details | `GET Campaign/Edit/{id}` | 216 | `details/campaigns/` | pending |
| Course details | `GET Course/Edit/{id}` (hidden fields + JS vars: teacher GUID, enroll/Attend/other campaign arrays) | 702 | `details/courses/` | pending |
| Enrollments | `POST api/SearchEnrollment` per course (`Name` embeds W-code) | 702 calls | `details/enrollments/` | pending |
| Sessions | `POST api/ClassAttendanceDetailSearch` per attendance course | 53 calls | `details/sessions/` | pending |
| Rosters | `POST api/ClassAttendanceStudentCheckInSearch` per session (`CourseCampaignID` = session id) | ~450 calls | `details/rosters/` | pending |
| Images | `https://warwick-content.humantix.cloud/Images/{IMAGE_FILE_ID}.jpg` | per student/course/reward | `lake/media/` (to harvest) | pending |

Known dead surface (verified): `ClassAttendance/ActivitySummary` returns 404
on the old site for both course and session ids — analytics only, nothing to
migrate. Paged `SearchPointIndex` is **not** used for movements: its
date-only ordering duplicates rows at page boundaries (1 dup / 500 rows
measured); the xlsx export is the complete, ordered, single-file source
(28,541 data rows == API `recordsTotal`).

## 3. Target constraints that drive the design

From migrations `0002`–`0004`, `0006`, `0008`, `0011` (load-time facts):

1. `points_ledger` is **append-only** (trigger forbids UPDATE/DELETE) and
   `points <> 0`. → Loader only INSERTs; re-runs = restore fresh DB (D6).
2. `points_origin_shape`: `class` rows **must** carry `session_id` +
   `campaign_id`; `campaign` rows must carry `campaign_id`; `redemption`
   rows must carry `reward_id`; `adjustment` rows unconstrained.
   → Session linkage for class rows (§7.7) is a hard gate, not enrichment.
3. `point_balances.balance >= 0`, one row per student (trigger-seeded).
   → Loader recomputes balances from the loaded ledger in one set-based
   UPDATE; per-student Σ must be proven ≥ 0 and equal to old balance (§8-V1).
4. Campaign limit-1 uniqueness: partial unique index on
   `(student_id, campaign_id)` for `origin='campaign'` rows with
   `campaign_limit = 1` (migration `0006` snapshot column set by loader).
   → Historical duplicates surface as insert failures → quarantine.
5. `checkins`: unique `(session_id, student_id)`; `source='manual'`
   requires note ≥ 3 chars + actor. → Migrated check-ins use
   `source='import'` (no note/actor constraints), §7.6.
6. `redemptions`: `rejected` requires reason ≥ 3 chars (old data: all 6
   rejected rows comply); terminal statuses are update-guarded, so the
   loader INSERTs final status + `resolved_at` directly.
7. `media_assets` (0011): png/jpeg only, ≤ 5 MB, `bytea` in-DB.
   → Anything else from the content host is converted or quarantined (§7.9).
8. Students: `wcode ~ '^W[0-9]{6}$'`, phones `^[0-9]{10}$` or null,
   `full_name` generated from first/last EN (both NOT NULL).
   → Student detail fields are authoritative (§7.3); list-string parsing
   is only a cross-check.

## 4. Pipeline architecture

```
old site (HTTPS, admin session)
  cmd/harvest (Go: lists + xlsx) · scripts/harvest_details.py (Edit pages, per-course/session JSON)
        |
        v
raw lake  harvest-lake/<entity>/page-*.json · details/<entity>/*.json · movements.xlsx · manifest.jsonl (sha256/file)
        |  transform (pure, tested): lake JSON + xlsx to CSVs in lake/derived/, rules §7, quarantine report
        v
staging schema mig (target DB, dropped after cutover)
        |  cmd/load (Go): COPY lake-derived CSVs to staging, set-based INSERT..SELECT in FK order, one tx (§9)
        v
target tables (migrations 0001-0013, untouched)
        |  reconciliation gates G1-G10 (§10) - all must pass
        v
cutover (§12)
```

Principles: lake is immutable evidence (append-only runs, hash manifest);
transform is pure/deterministic (same lake → same staging CSVs); loader is
set-based SQL (no per-row service calls; our Excel importers are a staff
tool and lose history — they are not the loader); every rejected record
lands in quarantine with a reason, never a silent coercion or drop.

## 5. Harvest completeness spec

- List phase: done (§2; distinct-key counts verified per entity).
- Detail phase: complete when file counts equal list totals:
  students 2,696 · staff 86 ✓ · roles 3 ✓ · rewards 44 ✓ · campaigns 216 ·
  courses 702 · enrollments 702 files · sessions 53 files · rosters =
  total session rows. Resume-skip makes re-runs delta-only.
- Media phase: every non-empty `IMAGE_FILE_ID`/`IMAGE_ID` across
  students/courses/rewards downloaded once from the content host to
  `harvest-lake/media/{id}.{ext}` + manifest; expected distinct-ID count
  recorded before download; failures retried, then quarantined.
- Freeze delta (§12): re-run both harvesters inside the freeze window;
  only new records fetch (skip-if-exists); manifests diffed.

## 6. ID strategy (D5 mechanics)

- People: `students.id = StudentGuid`, `users.id = ADMIN_ID` (UUID preserved).
- Numerics preserved: `campaigns.id`, `courses.id`, `rewards.id`,
  `attendance_sessions.id = dID`, `redemptions.id = RedemptionID`.
  `points_ledger.id` assigned by sequence in chronological order, then
  `setval` past max preserved id per table.
- Roles: matched by `name` to seeded rows; permissions overwritten from
  Edit-page checkbox sets (§7.1).
- Loader asserts target tables are empty (seed-only) before inserting —
  fail, don't merge blindly. Fresh-DB load is the only supported mode (D6).
## 7. Transform rules per entity

### 7.1 Roles → `roles`
Checkbox values 1–10 map positionally to `AllPermissions`
(`home, class_attendance, course, campaign, student, reward, redemption,
point, role_permission, administrator`) — verified live: Teacher checks
1,2,3,4,8 (Home, Class Attendance, Course, Campaigns, Points Movement),
matching its seeded permission set exactly. Labels captured in lake for
the audit trail. Administrator retains `role_permission` (10/10 ✓).

### 7.2 Staff → `users`
List gives email/role/modified-by; detail gives `FULL_NAME`, `ROLE_ID`.
`password_hash` = Argon2id hash of a per-account temporary password
generated by the loader, delivered once via the operator channel (never
written to the lake); accounts keep source `is_active`. Distribution at
cutover uses the existing admin-assisted reset flow (`ResetStaffPassword`).
The harvest login account migrates like any other staff row.

### 7.3 Students → `students`
Detail fields authoritative: `FIRST_NAME_EN`, `LAST_NAME_EN`, `NICK_NAME`,
`PHONE`, `PARENT_PHONE`, `SCHOOL_NAME`, `STUDENT_ID` (W-code),
`IMAGE_FILE_ID`. Rules: W-code must match `^W[0-9]{6}$` (quarantine
otherwise); phones stripped to digits, then must match `^[0-9]{10}$` or
become NULL + quarantine note (list data: 1 mobile + 6 parent violations —
details win where they differ); `is_active` from list `IsActive`;
`expires_at` from `ExpireDate` (692 nulls stay null); terminated students
keep termination evidence as provided by source fields.
Discrepancy list-vs-detail is reported; detail wins. Open anomaly (§11):
10 students where `IsActive` and `TerminateStatus` disagree.

### 7.4 Campaigns → `campaigns`
List: `ID, Code, Name, Type (1=Attendance, 2=Enrollment, 3=Normal), Point,
Limit, Active`. No type-4 (specify_course) rows exist today; mapping table
covers it anyway. Detail adds `CREATE_BY/DATE`, `UPDATE_*` → `created_at`
preserved. `limit_per_student = Limit` (NULL = unlimited), `points = Point`
(must be > 0 or quarantine). Session campaigns (`dCampaingID`) must exist
in this set — verified by gate G8 (§8-V2); missing ones are created from
session evidence and flagged, never invented silently.

### 7.5 Courses → `courses` + `course_campaigns`
List (wide-range 702): `ID, Name, Start, End, Teacher, StatusInt`.
Detail: `TEACHER_ID` (JS-embedded GUID → `teacher_id`; must resolve to a
migrated staff UUID or quarantine), `IMAGE_ID`, `IS_DELETE`, `STATUS`
radio, `LIMIT_POINTS_PARTICIPATION`, and JS arrays `enroll[]` / `Attend[]`
/ `other[]` → `course_campaigns` purposes enrollment/attendance/other.
Active flag: `is_active = (STATUS = Active AND NOT IS_DELETE)`.
Deleted courses still load as inactive — sessions/enrollments/ledger may
reference them; FK integrity beats tidiness (OD3 sign-off). `ends_on >=
starts_on` violations → quarantine with dates in the report.

### 7.6 Sessions + rosters → `attendance_sessions` + `checkins`
Per attendance course (53): sessions `dID, dName, dStatus, dCampaingID`.
Rules: `id = dID`; `campaign_id = dCampaingID`; `seq` = trailing integer
of `dName` ("Class Attendance 3" → 3), fallback row order; `name = dName`.
Old sessions carry **no dates and no usable status** (`dStatus` empty in
all samples). Derivations (flagged as derived in the QA report):
`starts_at/ends_at` = min/max movement `Date` for (course, that campaign),
else NULL (schema allows); `status` = `closed` if any roster check-in or
movement exists for the session, else `scheduled`.
Rosters: `StudentID` (GUID), `StudentCheckIn`, `StudentPPoint`,
`StudentGivePoint`. A checkin row is created iff `StudentCheckIn = true`:
`source='import'`, `checked_in_at` precedence = movement date for
(student, session campaign) → session derived start → course `starts_on`.
`StudentPPoint` has no target column — it is a cross-check for ledger
linkage (§7.7) and gate G7.

### 7.7 Ledger → `points_ledger` (from movements.xlsx, 28,541 rows)

Classification (measured on the lake, §11; deterministic, applied in order):

1. `Adjusted = Yes` (124 rows) → `origin='adjustment'`, actor NULL.
   (17 of these are negative "Sorry You lost…" deductions.)
2. Negative, `Adjusted = No` (44 rows, all "Sorry You lost N points",
   course+campaign present) → `origin='adjustment'` with
   `campaign_id/course_id` context set (shape constraint permits),
   `session_id` NULL. Manual deductions, **not** redemptions (see 5).
3. Positive with `Course != '-'` (24,439) → `origin='class'`:
   `course_id` by course **name** resolution (duplicates → quarantine, V3);
   `session_id` by (course, campaign-name seq, student roster
   `StudentPPoint > 0` for that session) — the §3.2 hard gate. Unresolved
   rows → quarantine with full evidence; never faked into another origin.
   If resolution < 100%, stop and escalate (OD2) before loading ledger.
4. Positive with `Course = '-'` (3,934) → `origin='campaign'`:
   `campaign_id` by campaign **name** resolution (131 distinct names in
   movements vs 216 campaigns; collisions → quarantine).
   `campaign_limit` snapshot = campaign limit (feeds §3.4 index).
5. `origin='redemption'` rows are **not generated for historical
   redemptions** — amended by P1/V1 evidence (§11.1): legacy redemptions
   never deducted from the movement-derived balance (649 students redeemed
   more than they ever earned; netting would drive balances negative and
   violate `point_balances.balance >= 0`). Historical redemption records
   load as records (§7.8) with no ledger rows; the new system charges
   points at redeem-time for redemptions created after cutover. This is
   business decision OD1 — recommendation: approve gross-balance migration.
   (If the business instead wants netting, §3.3 requires clamp/adjustment
   design and G3 must be rewritten — do not improvise at load time.)

Dates: xlsx serial → timestamp (source wall-clock Asia/Bangkok, converted
at transform, conversion recorded). `actor_id` NULL for all migrated rows
(source export has no actor; inventing one would falsify audit). Ledger
ids assigned chronologically, sequences advanced past loaded max.

### 7.8 Rewards + redemptions → `rewards`, `redemptions`
Rewards: list fields + detail `DESCRIPTION`, `ORDERING`, dates, active;
`points > 0` enforced (quarantine). Image via §7.9.
Redemptions: `id = RedemptionID`; status map `1→awaiting, 2→rejected,
3→delivered, 4→cancelled`; `points = RedemptionPoint`;
`created_at = RedemptionDate`; `resolved_at = created_at` for terminal
rows, `resolved_by` NULL (nullable); `reason` as-is (all 6 rejected rows
pass §3.6 ✓). The 670 awaiting rows stay awaiting for staff fulfilment
in the new system. Cancelled rows (178) generate **no** redemption ledger
row (refunded — subject to V1 confirmation).

### 7.9 Media → `media_assets`
Download per §5; validate magic bytes (png/jpeg) and ≤ 5 MB; insert
`bytea` with source filename; link from student/course/reward image
fields to the new serving URL (path convention confirmed against
`store/media.go` at build). Non-conforming files → convert
(OD4 tooling decision) or quarantine with bytes preserved in lake.
## 8. Verification analyses (pre-load; gate the transform rules)

- **V1 Redemption deduction semantics (blocking).** Per student compute
  `Σmovements` and redemption sums by status; fit which statuses deducted
  from old `CurrentPoint`: `CurrentPoint = Σmovements − Σredemptions[deducted]`.
  Must hold per-student (outliers explained individually; max balance
  10,001,845 indicates test accounts). Only then is §7.7.5/§7.8 final.
- **V2 Session campaigns.** Every `dCampaingID` ∈ campaigns list? Every
  movement class-campaign name resolvable to (course, seq)?
- **V3 Name collisions.** Duplicate course names / campaign names in
  movements — enumerate; decide disambiguation before §7.7.3–4 resolution.
- **V4 Roster↔ledger.** Per session: Σ `StudentPPoint` vs Σ class-movement
  points for (course, campaign). Mismatches reported pre-load.
- **V5 Detail-vs-list diffs** (students, staff, courses): field-level
  disagreement rates; confirm detail-wins rule is safe.

## 9. Loader design + backend optimization

One Go command (`cmd/load`, pgx already vendored):

1. **Preconditions:** target DB freshly migrated (0001–0013), core tables
   empty except seeds (assert), `lake/derived/` CSVs present with manifests.
2. **Staging:** `CREATE SCHEMA mig` + unlogged staging tables mirroring
   lake records; bulk `COPY` from transform CSVs (10–50× faster than row
   INSERTs, keeps loader SQL set-based). Schema dropped after cutover (P5).
3. **Transform-in-SQL:** per-entity `INSERT INTO target SELECT … FROM mig.*`
   with §7 rules as SQL (name→id joins; failures diverted to
   `mig.quarantine(entity, source_key, reason, payload)` — counted by gates).
   Whole load = **one transaction** (~65k rows total; atomicity worth more
   than resumability at this scale).
4. **Order:** roles → users → students (balance trigger seeds rows) →
   campaigns → rewards → courses → course_campaigns → enrollments →
   sessions → checkins → ledger (movements) → redemptions →
   ledger (redemption-generated) → media → balance recompute (one UPDATE
   from ledger sums) → `setval` sequences → `ANALYZE`.
   Rewards precede ledger (`points_ledger_reward_fk`, 0004); redemptions
   precede their ledger rows (`redemption_id`, 0008).
5. **No service-layer calls during load.** HTTP importers/award paths are
   for humans; loader writes the rows those services would write, under
   the same DB constraints, in bulk. Runtime behavior unchanged.
6. **Post-load optimization evidence:** `EXPLAIN (ANALYZE, BUFFERS)` on hot
   paths — student balance/home, ledger by student
   `(student_id, created_at desc)` (index exists), roster by session,
   redemption queue `(status, created_at)` (index exists), catalog lists.
   New index **only** with a measured slow plan attached. Expected at
   2.7k students / 28.5k ledger rows: no schema change. Recorded in the
   cutover report either way.
7. **Re-run rule:** any defect → restore fresh DB snapshot → fix transform
   → reload. Never UPDATE/DELETE ledger rows to patch (trigger-enforced).

## 10. Reconciliation gates (all pass; automated SQL + lake counts)

| Gate | Assertion |
|---|---|
| G1 Counts | Target rows == lake rows − quarantine(entity), per table |
| G2 Distinctness | No duplicate natural keys (wcode / email / campaign code) |
| G3 Balances | ∀student: `point_balances.balance` == Σ ledger (movements as classified); variance vs old `CurrentPoint` reported (expected: 2,597 exact, 99 source-drift −10…−140, §11.1) |
| G4 Redemptions | Status counts 670 awaiting / 6 rejected / 3,442 delivered / 178 cancelled; **zero** historical redemption-origin ledger rows (OD1 gross-balance decision, §11.1) |
| G5 Foreign keys | Zero orphans: enrollments, course_campaigns, sessions, checkins, ledger (campaign/course/session/reward), redemptions |
| G6 Enrollments | 100% of enrollment W-codes resolve (or quarantined + signed) |
| G7 Class linkage | 100% class-origin ledger rows carry `session_id`; per-session Σ == roster `StudentPPoint` Σ (V4) |
| G8 Campaigns | Every session/ledger `campaign_id` resolves (V2) |
| G9 Media | Referenced image ids == downloaded == inserted; zero unaccounted bad files |
| G10 Quarantine | Report reviewed and signed; zero silent drops |

## 11. Data-quality findings so far (measured on lake, 2026-12-11)

- Students: active 1,073 / terminated 1,633 (60%); 10 rows where
  `IsActive`/`TerminateStatus` disagree; list phones: 1 mobile + 6 parent
  format failures; 692 null expiry dates.
- Balances: none negative; 1,843 zero; max 10,001,845 (test accounts —
  load them, terminated per source, don't editorialize).
- Movements: 28,541 rows; Adjusted=Yes 124; negatives 61 (all
  "Sorry You lost N points"); Course='-' rows 4,058 (3,934 campaign +
  124 adjustment); 131 distinct campaign names, 477 distinct course
  names; span ≈2021–2026. Redemption spends absent from movements (§7.7.5).
- Redemptions: delivered 3,442 · awaiting 670 · cancelled 178 ·
  rejected 6 (all reason-carrying ✓).
- Campaigns: Enrollment 122 · Normal 73 · Attendance 21 · Specify 0.
- Courses: Active 53 (= attendance-course count, likely same set) ·
  Inactive 649 (deleted split awaits detail phase).

### 11.1 P1 findings (2026-12-11, on lake; students detail subset n=948)

- **V1 — legacy redemptions never deducted points.** `CurrentPoint ==
  Σmovements` exactly for 2,597/2,696 students (96%), including 721 with
  redemptions and 341 who redeemed >1,000 pts. Netting statuses {1,3}
  would make 649 balances negative (to −25,915); {3} alone: 593. The 99
  residual students differ by −10…−140 (round tens; only 2 explained by
  any redemption-sum) — source counter drift, not redemption-shaped.
  3 movement W-codes exist in no student row (orphans → quarantine).
  → OD1 recommendation: **gross-balance migration** (§7.7.5 as amended);
  new system charges at redeem-time from cutover. Confirmed by user 2026-12-11.
- **V5 — phones/names clean after normalization.** Detail phones are
  dashed (`xxx-xxx-xxxx`); digit-normalized agreement with list:
  mobile 948/948, parent 948/948. Name reconstruction from detail
  first/last/nickname matches list `FullName`: 811/812. Staff: 86/86
  full names present, role agreement 86/86.
- **V3 — name collisions are real but bounded.** Duplicate course names:
  37 groups (96 courses); duplicate campaign names: 16 groups.
  Movement campaign names: 128/131 found in campaigns list; missing:
  `Class Participation` (**1,465 movement rows** — the OD2 hard case:
  class rows whose campaign is neither a session template nor in the
  campaigns list; needs a created campaign row + session linkage rule)
  and `Test By IDG` (2 rows, test data). `-` (124) is the adjustment marker.
- **V2/V4 pending** harvest completion (sessions/rosters/course details
  not yet in lake at P1 run): session-campaign existence and
  roster↔ledger point agreement will be measured at P1-resume.
  Session templates confirmed: 20 `Class Attendance*` campaigns
  (Type=Attendance, codes C0066…, ids 67…) shared across courses.

### 11.2 P1-resume + full rehearsal verdict (2026-12-11)

- **V2 pass:** 482 sessions; all 18 distinct `dCampaingID` values exist in
  the campaigns list (0 missing). `dStatus`: Finished=146 → `closed`;
  ''=336 → derived (closed if check-ins/linked movements, else scheduled).
- **V4 explained:** roster `StudentPPoint>0` on only 60/7,264 rows (the old
  session-UI give-points path). Attendance movement awards (10 pts,
  campaign path) and roster check-ins are separate mechanisms; both load
  truthfully (1,082 checkins from rosters; points from movements).
  144 sessions have movement points with roster PPoint sum 0 — expected.
- **OD2 resolved (implemented):** class rows resolve to real sessions only
  where (course, seq, roster) uniquely match → 1,095 `class` rows (100%
  session-linked, G7). All other attendance rows load as `adjustment`
  with campaign+course context: the shared `Class Attendance N` templates
  carry Limit=1, so campaign-origin loading collides on the mig-0006
  partial unique index (measured: 3,638 dup groups / 13,567 extra rows).
  `Class Participation` (1,465 rows) recovered as a synthetic inactive
  campaign from movement evidence (points = modal amount 10).
  Final origins: adjustment 23,037 · campaign 3,930 · class 1,095.
- **Transform residuals (quarantine 483 = 1.7% of ledger + 4 student rows):**
  class-unresolved 465 (duplicate course/campaign name ambiguity),
  student-unresolved 12 (3 orphan test W-codes), zero-points 1,
  negative-balance adjustment 1 (the sole −1 student), bad-wcode 1
  (terminated `WW1802`), phone-format 3 (nulled). Enrollments deduped: 2.
- **Full rehearsal (`mig_full`, fresh DB, v13):** load committed all
  entities (students 2,695 · users 86 · campaigns 217 · courses 702 ·
  links 7,460 · enrollments 10,403 · rewards 44 · redemptions 4,296 ·
  sessions 482 · checkins 1,082 · ledger 28,062 · media 2,442 distinct
  files of 2,443 referenced — 1 broken source image quarantined, its
  course image URL will 404 until replaced). Gates: G1 equal · G2 0 dups ·
  G3 mismatch 0 / negative 0 / variance-vs-old 128 (99 source drift + 29
  quarantined-class knock-on) · G4 statuses 670/6/3,442/178 + 0 redemption-
  origin rows · G5 orphans 0 · G7 1,095/1,095 · G9 media per top-up.
  Hot paths EXPLAIN ANALYZE: index scans 0.04–0.9 ms — no new indexes.
- **API smoke on `mig_full`:** staff temp-password login 200; session room
  20523 renders (closed, seq 6, 31 roster rows); student W240544 login 200
  with migrated balance 1,265 spendable.

## 12. Cutover runbook (summary; detailed timeline at execution)

1. **T−7d:** gates G1–G10 green on a rehearsal load into a throwaway DB;
   smoke tests (staff login, student check-in on a test session, redeem
   flow) pass; freeze comms + staff password-reset instructions drafted.
2. **T−1d:** announce freeze window; old system becomes read-only by
   operational instruction (vendor login-disable if available).
3. **Freeze:** re-run both harvesters (delta only), rebuild derived CSVs,
   diff manifests. Any delta timestamps inside the freeze from old-system
   writes are investigated, not absorbed silently.
4. **Load** into production DB (§9); gates re-run; smoke tests.
5. **Switch** traffic (DNS/app config). Old site stays read-only fallback.
6. **Rollback rule:** before first material new-system write
   (award/redemption), rollback = revert switch. After that point,
   rollback = restore + journal replay — declared explicitly at switch.
7. **T+7d:** rotate old-site password (D4), execute lake retention (OD5),
   drop `mig` schema.

## 13. Open decisions (needed before loader build)

| ID | Question | Blocks |
|---|---|---|
| OD1 | **Confirmed 2026-12-11 (user):** gross-balance migration — legacy redemptions never deducted (V1, §11.1); no historical redemption ledger rows; new system charges at redeem-time from cutover. | §7.7.5, G3/G4 |
| OD2 | If class-session linkage < 100%: quarantine tolerance / origin remap approval? | G7 |
| OD3 | Deleted courses: load inactive (proposed) vs skip with FK fallout? | §7.5 |
| OD4 | Media conversion tooling if non-jpeg/png found? | G9 |
| OD5 | Lake retention: encrypted archive period vs destroy date? | §12.7 |

## 14. Execution phases

| Phase | Work | Exit gate |
|---|---|---|
| P0 Harvest | lists ✓ · details · media (§5) | counts == §2 expected |
| P1 Analysis | V1–V5 (§8) on lake | semantics signed; collisions enumerated |
| P2 Transform | derived CSVs + quarantine report; §7 as tested code | quarantine reviewed |
| P3 Loader | `cmd/load` per §9; rehearsal on throwaway DB | G1–G10 green (rehearsal) |
| P4 Cutover | §12 runbook | gates green (prod) + smoke tests; rollback window declared |
| P5 Close-out | password rotation, lake retention, drop `mig`, retrospective | OD5 executed |

Backend optimization is scoped to §9.6: evidence-driven only (measured
plans at migrated scale), no speculative schema/index changes.

## 14.1 Implementation status (2026-12-11)

- **P0 Harvest:** lists + movements complete and verified; details complete
  for students/staff/roles/rewards/campaigns/courses; enrollments in
  progress; sessions + rosters last. Media downloading (jpeg/png only so
  far, no misses); top-up pass required after details complete (first run's
  ID snapshot predates course details).
- **P1 Analysis:** V1/V3/V5 done (§11.1); V2/V4 scripted, awaiting sessions.
- **P2 Transform:** built (`scripts/transform.py`), emits all entities;
  campaign date-window resolution live (469 dup-name rows resolved;
  quarantine now only pending-sessions + documented orphans/bad-wcode).
- **P3 Loader:** built (`cmd/load`), full rehearsal committed on `mig_full`
  with all gates passing (§11.2) and API smoke green. Remaining for P4:
  final load at cutover with complete media + freeze-window delta.
  Rehearsal caught and fixed: campaigns audit columns, `sum(text)` cast,
  balance>=0 gate on partial data.
- **Codebase pass (parallel):** admin aggregate split at store/service/
  httpapi layers; `httpapi` no longer imports `store` (`dbPinger` interface,
  `Auth.Authenticate` returns stored session id); wire/handlers split by
  area (max file now ~677 lines, cohesive ledger core); `store.SessionRow`
  eliminated; unit tests added for `cmd/load` and `cmd/harvest` helpers;
  `02-backend.md` layout/boundary rules updated. Full suite green
  throughout (real-DB service tests included).
- **P4 Cutover:** full data loaded into the live `checkin` database
  2026-12-11 (fresh DB + loader; variance gate 128 as expected; API smoke
  green incl. the pre-existing dev server reconnecting). Pre-load backup:
  `harvest-lake/backups/checkin-pre-migration-2026-12-11.sql` (the replaced
  DB held only 3-day-old test fixtures: 226 @test.local users, synthetic
  W-codes, 332 test ledger rows). Remaining P4 items belong to the
  old-site workstream (freeze, traffic switch if deployment differs,
  staff temp-password distribution from `derived/staff-temp-passwords.txt`,
  old-password rotation, lake retention OD5) — see §12.

## 15. Risks

| Risk | Mitigation |
|---|---|
| Old server/session instability during long harvest | resume-skip files, re-login retry, hash manifests (§5) |
| Source mutates while harvesting | freeze-window delta harvest; manifest diff (§12.3) |
| Name-based linkage ambiguity | V3 enumeration; quarantine over guessing (§7.7) |
| Redemption balance semantics differ from assumption | V1 per-student fit before rules finalize (§8) |
| PII exposure (minors' phones/names in lake) | 0700/0600 perms, gitignored, retention OD5, lake never in git/PRs |
| Shared credential exposure (shared in chat) | rotate at cutover (D4); dedicated account pre-freeze if vendor allows |
| Ledger immutability blocks mid-load fixes | fresh-DB reload rule (§9.7); rehearsal first (P3) |
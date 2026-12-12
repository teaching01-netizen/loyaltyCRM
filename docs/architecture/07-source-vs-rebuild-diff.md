# Source vs Rebuild — Feature Diff Only

> **Date:** 2026-12-09 · **Source:** `https://warwick.humantix.cloud/admin/` (live, read-only tour)
> **Rebuild:** this repository
> **Companions:** `warwick-admin-feature-map.md`, `warwick-web-client-feature-map.md`,
> `05-rebuild-parity.md`, `06-whats-missing.md`
>
> **Implementation status (2026-12-09):** backlog items F1-F11 from section 11 are implemented in this repository (see section 13 for the per-item record and evidence). F12 is closed by decision (keep sign-in-required browsing; no How-to page). The comparison tables below describe the state before that implementation pass.
>
> **Scope of this document:** features and user-visible behaviour only.
> The rebuild keeps its own stack and code design (one Go binary, PostgreSQL,
> React app, append-only points ledger, service/store/domain layering).
> Stack, framework, and internal-design differences are **not** listed here.
> Every item below is something a user can see, do, or be affected by —
> and the action column means “add/change this feature inside our existing design”.

## Status words

| Status | Meaning |
|---|---|
| **Same** | Feature exists with the same behaviour for the user |
| **Missing** | Source has the feature, rebuild does not → build it in our design |
| **Different** | Both have the feature, behaviour differs → decision needed |
| **Ours extra** | Rebuild-only feature; keep it, source has no equivalent |
| **Both lack** | Neither system has it |

---

## 1. Feature summary

| Area | Same | Missing | Different | Ours extra |
|---|---:|---:|---:|---:|
| Access, staff, roles | 4 | 3 | 1 | 2 |
| Courses & enrolment | 5 | 3 | 2 | 1 |
| Class attendance & check-in | 5 | 0 | 3 | 4 |
| Campaigns & giving points | 4 | 3 | 1 | 0 |
| Students | 4 | 1 | 0 | 1 |
| Points & ledger | 3 | 2 | 1 | 2 |
| Rewards | 4 | 2 | 1 | 0 |
| Redemptions | 3 | 1 | 1 | 1 |
| Student-facing features | 4 | 2 | 2 | 3 |
| Reports, exports, audit | 1 | 2 | 0 | 3 |
| **Total** | **37** | **19** | **12** | **17** |

The rebuild already covers the core daily work: courses, campaigns, enrolment,
students, rewards, redemptions, class check-in by QR, awarding points with limits,
and student spending. What remains is mostly **bulk operations and reporting**
(import, global movement, exports) plus a few **point-rule behaviours** that must
be decided before real data is migrated.

---

## 2. Access, staff accounts, and roles

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| A1 | Staff sign-in (email + password) | Yes | Yes | **Same** |
| A2 | Forgot / reset password | “Forgot Password?” flow exists | No reset flow; an administrator sets passwords | **Missing** → add staff password reset |
| A3 | Stay signed in; session expiry | Yes (single active session — signing in elsewhere can end the other session) | Yes, multiple sessions allowed; user can list and revoke own sessions at `/account` | **Different + Ours extra** — keep ours; listing/revoking own sessions is a feature source lacks |
| A4 | Staff account list | 86 accounts: role, email, modified by/date | Staff list with role, active state | **Same** |
| A5 | Create staff account | Yes | Yes (administrator only) | **Same** |
| A6 | Edit staff role / deactivate | Yes | Yes (patch role, activate/deactivate) | **Same** |
| A7 | Hard-delete staff / roles / courses etc. | Delete buttons exist (except protected `C0001` campaign) | No hard delete anywhere: deactivate, archive, terminate, reactivate instead | **Different (deliberate)** — keep ours; history must never vanish under an append-only ledger |
| A8 | Role list with permission count | 3 roles: Administrator 10, Teacher 5, Tester 0 | Role list with editable permissions | **Same** |
| A9 | Create a new role | Yes | No — roles are fixed; only editing permissions is possible | **Missing** → add role create |
| A10 | Delete a role | Yes | No | **Missing** → add role delete (with guard: cannot delete a role in use; cannot strand the system without an administrator) |
| A11 | Edit role permissions (10 checkboxes) | 10 fixed permissions (see table below) | Same 10 permissions, editable; refuses unknown flags and an administrator removing its own role-edit permission | **Same** |
| A12 | Built-in role presets | Teacher = Home, Class Attendance, Course, Campaigns, Points Movement · Tester = **none** | Teacher preset includes Student Profile + Rewards instead of Campaigns + Points Movement · Tester preset includes Home | **Different** → correct the seed presets to match the live source |

The 10 permissions (source label → rebuild meaning): Home, Class Attendance,
Course, Campaigns, Student Profile, Rewards, Redemption, Points Movement,
Role & Permission, Administration.

---

## 3. Courses and enrolment

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| C1 | Course list with search and filters | 205 courses; name search, date range, status filter; columns: name, cycle, cycle status, teacher, status, enrolment | Search list with cycle state (in cycle / upcoming / ended, decided by the server), teacher, active state | **Same** |
| C2 | Create / edit course | Name, detail, cycle dates, teacher, status | Same fields | **Same** |
| C3 | Course image | **Required file upload**, 1920×1280 png/jpg | Optional image **link** (URL text field) | **Missing** → add image upload (see F4 in §10) |
| C4 | Course active/inactive | Inline toggle + status on form | Activate/deactivate action | **Same** |
| C5 | Delete course | Delete button | Archive (deactivate) only | **Different (deliberate**, see A7) |
| C6 | Enrol students (search + add) | Search enrolled, add by search-select; table shows student, added-by, date | Search + add (up to 500 at once), enrolment list, unenrol | **Same** |
| C7 | Enrolment **import from Excel** + template download | Template button + Import button on the enrolment page | No import, no template | **Missing** → build (F1) |
| C8 | Course **import from Excel** + template | Template + Import on course list | No | **Missing** → build (F1) |
| C9 | Link enrolment campaign to a course | Single enrolment campaign per course | Single enrolment campaign per course | **Same** |
| C10 | Link attendance campaign(s) to a course | **One attendance campaign per class** (a course with 10 classes links 10 campaigns, each with its own points/limit) | **One attendance campaign for the whole course**; all classes share it | **Different — decision required (F3, §10)**. User-visible effect: in source a student can earn the attendance award once **per class**; in the rebuild, if that shared campaign has a limit of 1, the student can earn it only **once per course** |
| C11 | Link “Other” campaigns to a course | Multi-select `Other[]` on the course form | Not offered on the form (database supports the link type) | **Missing** → add Other-campaign picker (F8) |
| C12 | Limit participation points per class | Optional number on course form; blank = unlimited | Same field, same meaning | **Same** |
| C13 | Classes (sessions) are generated for the course | One session per attendance campaign, named per class | Sessions generated from a class count, named “Class Attendance N” | **Same** outcome, different generation rule (see C10) |
| C14 | Dates/times per class | Session list shows only class name + status; no per-class dates | Same in practice (no per-class dates are asked for) | **Both lack** |

---

## 4. Class attendance and check-in

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| K1 | Pick a course → see its classes | Course list → class list (name + status) | Course list → classes under the course; “Open room” jumps straight to the live/next class | **Same**, faster arrival |
| K2 | Show a QR code for the class | Modal popup: QR image with countdown; auto-refreshes; **closes itself after 5 refreshes** | Persistent room screen: QR stays up, rotates server-side, shows remaining rotations; teacher restarts explicitly after the cycle ends; reopening a closed class starts a fresh cycle | **Different (deliberate)** — keep ours; the feature rule to preserve is “a code is usable only for the current rotation (and the one just before)” |
| K3 | Student checks in by scanning | Scan in LINE app → OAuth → check-in; points modal afterwards | Scan → check-in with **no login** (open the QR link, confirm); or signed-in student taps check-in from their class list with no scan at all | **Same** core feature, **Different** doors (**Ours extra**: no-scan check-in for signed-in students) |
| K4 | Duplicate scan | Treated as already checked in (no double record) | Idempotent: second scan answers “already checked in”, silently | **Same** |
| K5 | Roster during class | Server-loaded roster table: checked-in mark, participation points | Live roster over a live stream: checked-in students appear immediately, with source and actor for staff-added rows | **Same**, plus live updates (**Ours extra**) |
| K6 | Award points in class | Type any integer in a popup prompt | Stepper with a sane maximum (1000 per award); disabled with a sentence when a limit is reached (“Limit reached for this class”) | **Same** feature, better guardrails |
| K7 | Per-class participation limit | Enforced (course setting) | Enforced, same setting | **Same** |
| K8 | Per-campaign award limit in class | One award per class campaign (limit 1 per class campaign) | Campaign limit counts across the whole shared campaign — see C10 problem | **Different** until C10 is decided |
| K9 | Undo an award | Not available in class screen (correction happens later as a manual negative adjustment) | Undo button writes a linked correction entry; cannot undo twice; cannot undo a correction | **Ours extra** — keep |
| K10 | Manual check-in by staff | **Not possible** — check-in comes only from student scans | Staff can add a check-in with a required note; the row shows who added it and why; staff-added rows can be removed again | **Ours extra** — keep |
| K11 | Absence list | Not in source admin | Absence list per class, absence notes, CSV download | **Ours extra** — keep |
| K12 | Scan also awards points | Yes (points modal after check-in) | Yes, when the class campaign qualifies; if the rules refuse, the check-in still stands and the teacher awards by hand | **Same** |
| K13 | Terminated / expired / not-enrolled student scans | Refused (terminated students are hidden from rosters) | Refused with a specific sentence each (terminated, expired, not enrolled) and **no** check-in row written | **Same** |

---

## 5. Campaigns and giving campaign points

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| P1 | Campaign list (216) with filters | Name search, type filter, status filter; columns code, name, type, points, limit, status | Search/filter list with the same columns | **Same** |
| P2 | Create / edit campaign | Name, type, points, limit (blank = unlimited), active | Same fields (+ code) | **Same** |
| P3 | Campaign types | Attendance, Enrollment, Normal, Specify Course | Same four types | **Same** |
| P4 | Give Normal campaign points to students | Dedicated page: search/add students (list with by/date), amount = campaign’s | “Give points” sheet on the campaign: pick students, amount = campaign’s, per-student success/failure report | **Same** |
| P5 | Give points from an **Enrollment** campaign | Happens **automatically when a student enrols** | Never happens automatically — enrolment awards nothing | **Missing** → build (F2). This is the most important missing point rule |
| P6 | Give **Specify-Course** campaign points | Dedicated course-scoped award page | Type exists, but no course-scoped award screen | **Missing** → build (F8) |
| P7 | Campaign **import + template** | Template + Import on campaign list and on Give Points pages | No | **Missing** → build (F1) |
| P8 | Campaign limits (once / N times / unlimited) | Limit field; blank = unlimited | Same | **Same** |
| P9 | Attendance campaign given directly | Not applicable (awards happen in class) | Refused with a sentence (“awards through a class”) | **Same** intent |
| P10 | Delete campaign | Delete button (not for protected `C0001`) | Deactivate only | **Different (deliberate**, see A7) |

---

## 6. Students

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| S1 | Student list (2,696) | Search, status filter; W-code, name, school, both phones, terminate status, expiry date | Search list with the same identity fields | **Same** |
| S2 | Create / edit student | W-code, first/last name, nickname, student phone, parent phone, school | Same fields (+ avatar link) | **Same** |
| S3 | Terminate / reactivate student | Terminate control on the form + status toggle | Terminate and reactivate actions, each confirmed | **Same** |
| S4 | Student **import + template** | Template + Import on the list | No | **Missing** → build (F1) |
| S5 | Student expiry date | Shown in list; expired students are inactive | Same, honoured at sign-in and check-in | **Same** |
| S6 | Delete student | Delete button | Terminate only | **Different (deliberate**, see A7) |
| S7 | Student sign-in for their own pocket | Via LINE login + a linking form (W-code + phones) | W-code + phone sign-in (student or parent phone), remembered on the device | **Same** feature outcome (prove number + a phone the school holds), different door — see §9 |

---

## 7. Points and ledger

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| L1 | Student balance list | 2,696 students with current points, student search | Balances shown on student pages/home; no global balance list screen | **Different** → a simple balance list is cheap to add if staff want it (F6 covers the reporting need) |
| L2 | Points movement history | **Global screen**: all movements (28,533), filter by student/campaign/course/date/adjusted, signed points, human-readable description, **Export** | Per-student history only: month-by-month ledger for one student + CSV per student | **Missing** global movement + export → build (F6) |
| L3 | Manual adjustment | Choose a **preset** (124 presets: reason + signed points), apply to a student | Free-form: type signed points + a reason (required, min. length); floor at zero enforced | **Different** → decide presets yes/no (F7) |
| L4 | Corrections cannot rewrite history | Achieved socially: negative adjustment rows (“Sorry You lost 20 points…”) | Achieved structurally: append-only ledger, corrections are new linked rows, database refuses edits/deletes | **Same outcome, ours stronger** |
| L5 | Reconciliation (balance vs ledger) | Not visible in source | Built-in check + repair command | **Ours extra** |
| L6 | Balance can never go below zero | Implied by flows | Enforced on every write under lock | **Same** |

---

## 8. Rewards and redemptions

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| R1 | Reward catalogue (staff) | 44 rewards: ordering, name, image, redeem points, window, status, **current redeemed count** | Create/edit/deactivate with image preview, window state (live/upcoming/ended), display order; **no redeemed count** | **Missing** count → add (F5) |
| R2 | Reward image | **Upload**, 1024×1024 | Image **link** | **Missing** upload → build (F4) |
| R3 | Reward description | Rich-text editor (links, images, video, colours) | Plain text | **Different (deliberate)** — plain text is enough for a short blurb; revisit only if staff demand it |
| R4 | Redemption queue | 4,296 rows; filter by reward/status/name/dates; bulk select | Queue with status tabs (Awaiting/Delivered/Rejected/Cancelled), bulk actions | **Same** |
| R5 | Deliver redemptions (bulk) | Bulk deliver button | Bulk deliver; failures reported per row with the reason | **Same**, better reporting |
| R6 | Reject redemption with reason | Reject button | Reject with required reason (bulk allowed) | **Same** |
| R7 | **Export redemption queue** | Export button | No export | **Missing** → add (F5) |
| R8 | Status words | “Redeemed” = waiting for pickup, “Delivered” | “Awaiting”, “Delivered”, plus “Rejected”, “Cancelled” | **Different wording**, same states + two honest extra states |
| R9 | Student redeems with points | Yes (student web) | Yes (student pocket); insufficient-points students are told how many classes away they are | **Same**, better feedback |
| R10 | Student cancels a redemption | Via web bag (DELETE redeem) | Yes: cancels and **refunds points automatically** by correction | **Same**, plus automatic refund (**Ours extra** clarity) |
| R11 | Student bag (my redemptions) | Tabs: Redeemed / Recieved / Canceled (source spelling) | Bag with live status and where-to-collect guidance | **Same** |

---

## 9. Student-facing features (source `/web` vs rebuild pocket)

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| U1 | Browse courses & rewards **without signing in** | Public catalogue/home pages work logged-out | Browsing the pocket requires sign-in (or a recent scan session) | **Different** → decide: public read-only browsing yes/no (F12). Keeping ours (sign-in required) is defensible; it is a real feature difference |
| U2 | Sign in as a student | LINE login, then link W-code + phones on first use | W-code + phone sign-in; scan sessions also work | **Different door, same purpose** — keep ours (no LINE dependency, nothing secret in the page) |
| U3 | Check in by QR scan | LINE in-app scan → token → confirm button in a modal | Scan the room QR → check-in (open link alone can confirm for identified students) | **Same** feature, fewer steps |
| U4 | Check in **without** scanning | Not possible (scan is the proof) | Signed-in student can check in from their class list (`login` source) | **Ours extra** — deliberate; auditable as a different evidence type |
| U5 | My courses & class list | Yes, after login | Yes (`/student`, course detail with per-class state) | **Same** |
| U6 | Point history (by month) | Yes (`my-profile`, year + month picker) | Yes (ledger months in pocket + profile) | **Same** |
| U7 | “How to get Rewards” page | Single CMS image page | No equivalent page; arrival screen teaches in place | **Missing** → add only if staff want a content page (F12) |
| U8 | Points-earned feedback after check-in | Points modal | Arrival confirmation with points awarded (when the scan pays) and balance | **Same** |
| U9 | Remembered sign-in on the phone | LINE token persisted | Login sessions slide forward (180 days idle, 5-year cap); scan sessions fixed at 30 minutes | **Same** idea, explicit windows |
| U10 | “Continue: last room” arrival shortcut | Not present (home is a splash in admin; web home is a catalogue) | Not present | **Both lack** |

---

## 10. Reports, exports, and audit

| # | Feature | Source behaviour | Rebuild today | Status / action |
|---|---|---|---|---|
| T1 | Export points movement | Export button on global movement screen | Per-student ledger CSV only | **Missing** → build with F6 |
| T2 | Export redemptions | Export button on queue | No | **Missing** → build (F5) |
| T3 | Export class absences | Not in source | Absence CSV per class | **Ours extra** |
| T4 | Audit log (who did what) | Not visible in source | Full audit screen (administrator only): awards, corrections, check-ins, deliveries, role edits… | **Ours extra** (coverage still growing: some create/edit acts are not yet recorded — tracking exists in `06-whats-missing.md`) |
| T5 | Templates for import | Downloadable `.xlsx` templates per list | No | **Missing** → build with F1 |

---

## 11. Build backlog (feature-only; all inside our current design)

Ordered by value. Each item is a *feature* addition — no stack or design change needed.

| # | Build this feature | Source behaviour to match | Done when |
|---|---|---|---|
| F1 | **Excel import + templates** for students, enrolments, campaigns, courses, and Give-Points recipient lists | List page offers Template (download) + Import (upload); import reports per-row failures; a batch record is kept | Staff can download a template, fill it, upload it, and see exactly which rows failed and why; good rows are created; bad rows change nothing |
| F2 | **Enrollment campaign auto-award** | Enrolling a student in a course awards the course’s enrollment campaign points, respecting its limit | Enrol a student → balance increases by the campaign amount (once, or up to its limit); re-enrolling does not double-pay beyond the limit; failures are reported, enrolment itself stands |
| F3 | **Per-class attendance points** (decide C10) | Each class has its own attendance campaign; a student can earn the award once per class | A student attending 10 classes can earn the per-class award 10 times (subject to each class’s points, the per-class participation cap, and any course-wide rule staff set); scan-award behaves the same in every class, not only the first |
| F4 | **Image upload** for courses and rewards | Upload png/jpg (course 1920×1280, reward 1024×1024), shown in lists and catalogue | Staff upload a file (instead of pasting a link), see it replace the old image everywhere, and can still clear it; link field may remain as fallback |
| F5 | **Redemption export + “Current Redeemed” count** | Export button on the queue; count column on reward list | Queue exports to CSV with the applied filters; each reward shows how many times it has been redeemed |
| F6 | **Global points movement screen** | All students’ movements, filterable by student/campaign/course/date/adjusted, with CSV export and human-readable descriptions | Staff can answer “who received campaign X last month?” without SQL; export matches the filters |
| F7 | **Adjustment presets** (decision) | 124 named presets (reason + signed points) applied in two taps | *If adopted:* staff maintain a preset list and apply one to a student; the ledger still records reason + points + actor exactly as today. *If rejected:* keep free-form and close this item |
| F8 | **Specify-course awards + Other campaigns** | `GivePointSpecify` award page; `Other[]` picker on course form | Staff can attach other campaigns to a course and award a specify-course campaign to that course’s students |
| F9 | **Role create/delete + corrected presets** | Create/delete roles; Teacher = {Home, Class Attendance, Course, Campaigns, Points Movement}, Tester = {} | New roles can be created and deleted (guards: role in use, last administrator); fresh installs seed the live presets |
| F10 | **Staff password reset** | “Forgot Password?” flow | A locked-out staff member can reset via the existing admin-set flow or email link; sessions are revoked on reset |
| F11 | **Student balance list** (optional, small) | Global list of students + current points | Staff can scan balances without opening each student |
| F12 | **Student content decisions**: public browsing + How-to page | Catalogue browsable logged-out; `/howto` image page | *Decide:* allow logged-out read-only catalogue (our pocket still requires sign-in to spend/check in), and/or add a simple staff-editable how-to page. Default: keep current behaviour and close |

### Explicitly not building (feature decisions already made)

- LINE login for students (scan + phone-proven identity covers the job without a third party).
- Rich-text reward descriptions (plain text is enough; prevents broken/markup-heavy catalogue entries).
- Hard deletes of operational records (archive/terminate/deactivate instead).
- Self-closing QR modal (persistent room is the better feature).
- Single-session-per-staff enforcement (multiple sessions + revoke is better).
- A branding-only home page (courses list is home).

---

## 12. How to re-verify this diff

1. Sign in at `https://warwick.humantix.cloud/admin/` (read-only: open pages, read forms;
   never click QR generation, Give Points, Add, Delete, toggles, Deliver/Reject, Import, Submit).
2. Walk: Home → Class Attendance (course → class → roster) → Courses (Edit, Enrollment) →
   Campaigns (Edit, Give Points) → Student Profile (Edit) → Rewards → Redemption →
   Points (Movement, Adjustment) → Role & Permission (Edit 1–3) → Administrator.
3. In the rebuild, walk the same features: `/courses`, `/rooms/{id}`, `/admin/courses`,
   `/admin/campaigns`, `/admin/students`, `/rewards`, `/rewards/redemptions`,
   `/students/{id}` (ledger), `/admin/roles`, `/admin/staff`, `/admin/audit`,
   `/student`, `/checkin/{token}`.
4. `go vet` + `go test` + web typecheck/tests must stay green for any backlog item.
---

## 13. Implementation log (2026-12-09) — F1-F12 shipped

All items below were built inside the existing design (same layers, same ledger
write module, same route-table + permission model, same UI primitives).
Nothing in the "Explicitly not building" list was built.

| # | Feature | Shipped as | Evidence |
|---|---|---|---|
| F1 | Excel import + templates | `internal/xlsx` (stdlib-only reader/writer), `service.Import*`, import routes for students / enrolments / campaigns / courses / campaign-awards, template downloads, import buttons with per-row failure dialog on students, courses, enrolments, campaigns, and the award sheet; batch recorded in `import_batches` | DB tests `TestImportStudentsEnrollmentsAndAwards`, `TestImportCampaignsCoursesAndAwards`; HTTP smoke (template PK magic, import responses with row failures) |
| F2 | Enrolment auto-award | `Admin.Enroll` pays the linked enrolment campaign after the enrolment commits, via `Ledger.AwardEnrollment` (entry carries the course); refusals reported per student, enrolment stands | `TestEnrollAwardsEnrollmentCampaignOnce` (pay once, re-enrol pays nothing); smoke ledger balance 25 from the seed enrolment campaign |
| F3 | Per-class attendance points | Campaign limit for **class** awards is counted per session (`AwardsFromCampaignInSession`), preserving the source meaning "limit 1 = once per class" on the shared course campaign; course participation cap unchanged. Updated by e9a339b: the **manual** door is bounded by the per-class participation cap only (campaign limit bounds the automatic scan award), so repeat manual awards in one class pay until the class cap refuses `LIMIT_REACHED` | `TestClassAwardManualDoorBoundedByClassCapOnly` (supersedes `TestClassAwardCampaignLimitIsPerClass`) |
| F4 | Image upload | `POST /api/v1/media` (PNG/JPEG only, at most 5MB, decoded to verify), bytes in `media_assets`, served immutable at `/api/v1/media/{id}`; upload control beside the link field on course and reward forms (link remains as fallback) | `TestMediaUploadValidation`; smoke upload + public fetch (PNG magic) |
| F5 | Redemption export + redeemed count | `GET /redemptions.csv` with the queue's filters (Export CSV button on the queue page). The redeemed **count already existed** (`Reward.Redeemed` was in the store query, wire, types, and reward cards) — the earlier "missing" verdict was wrong and is corrected here | Smoke: CSV header row returned |
| F6 | Global points movement | `GET /points/movement[.csv]` (student/campaign/course/date-range/adjusted filters, cursor paging) + `/points` page section with Export CSV | Smoke: movement JSON + adjusted CSV row |
| F7 | Adjustment presets | **Adopted.** `adjustment_presets` catalogue with create/delete on the Points page; student ledger adjustment form offers presets (choosing one fills reason+points; applying still writes a normal adjustment entry) | `TestAdjustByPreset`; smoke preset create + apply |
| F8 | Specify-course awards + Other campaigns | Course form has the Other-campaigns picker; `Ledger.AwardCampaign` refuses specify-course awards unless the campaign is attached (Other link) to a course the student is enrolled in | `TestSpecifyCampaignRequiresLinkedEnrollment` (unattached refused, unenrolled refused, enrolled paid) |
| F9 | Role create/delete + presets | `POST/DELETE /roles` with guards (in-use role, last administrator role); migration 0011 sets Teacher = {Home, Class Attendance, Course, Campaigns, Points Movement}, Tester = {} | `TestRoleCreateDeleteGuards`; smoke create then delete 204; migrated DB shows the live presets |
| F10 | Staff password reset | Administrator-assisted reset on the staff row (`PATCH /staff/{id} {password}`): new hash + **all sessions revoked in the same transaction**, audited | Smoke: new password logs in, old password 401 |
| F11 | Student balance list | `GET /points/balances` + Balances section on `/points` | Smoke: balances returned with W-code/full name/balance |
| F12 | Public browsing / How-to | **Closed by decision.** Keep sign-in-required pocket; no How-to page (arrival screen teaches in place) | — |

Also shipped alongside: audit rows for course/campaign/student/staff/reward
create and update, terminate/reactivate, staff role/active/password, role
create/delete, preset create/delete, and imports (the previously unwired
audit constants now record their acts).

Verification for this pass: `go vet ./...`, `go test ./...`, full
`-race` DB suite against a migrated scratch database, web typecheck +
tests + production build (entry bundle within budget), and an HTTP smoke
run (fresh migrate + seed + binary) covering presets, templates, imports,
enrolment award, media, roles, CSVs, and password reset.
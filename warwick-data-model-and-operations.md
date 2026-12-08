# Warwick HumanTix — Data Model and Operational Logic

> Follow-up to `docs/warwick-admin-feature-map.md`. Explored 2026-12-04 read-only against the live site. Field names below are observed in the JSON returned by the site's own search endpoints; relationships and rules are inferred from forms, row actions, and inline JavaScript. No data was modified.

## 1. Identity model — two ID spaces

- **Internal GUID identity:** students, administrators, point balances, and check-in rosters use GUIDs (`UserID`, `StudentGuid`, `ADMIN_ID`, `StudentID` in the check-in DTO). Example student GUID: `6afb668e-5fc5-4653-98e5-3e112d8f72d3`.
- **Public student number:** `W######` (e.g. `W101011`, `W260252`) shown in Student Profile, Points, Redemption, and campaign recipient lists.
- **Numeric entity IDs:** courses (`ID` 2258), campaigns (`ID` 67, code `C0066`), class sessions (`dID` 20086), rewards (`RewardID` 13), redemptions (`RedemptionID` 4284).
- **Critical mapping:** the check-in session DTO pairs `dID` (e.g. 20086) with `dCampaingID` (e.g. 67, note the site typo). The `GivePoint(...)` call uses the campaign ID as `attendanceID` and the course ID as `courseID` — the point award is keyed to the attendance campaign, not the raw session row.
- **Media:** avatars and reward images are served from `https://warwick-content.humantix.cloud/Images/...`, not stored in the admin database payloads.

## 2. Entity map (observed fields)

### Administrator / Role / Permission

| Entity | Observed fields | Notes |
|---|---|---|
| Administrator | `ADMIN_ID` (GUID), `EMAIL`, `ROLE_NAME`, `CREATE_DATE`, `CREATE_BY`, `UPDATE_DATE`, `UPDATE_BY` | 86 accounts; login identity |
| Role | `ID`, `ROLE_NAME`, `LIST_PERMISSION` (0/5/10), `CREATE_DATE`, `CREATE_BY`, `UPDATE_DATE`, `UPDATE_BY` | 3 roles: Administrator, Teacher, Tester |
| Permission | 10 fixed feature flags | Home, Class Attendance, Course, Campaigns, Student Profile, Rewards, Redemption, Points Movement, Role & Permission, Administration |

### Student

| Field | Example | Meaning |
|---|---|---|
| `StudentGuid` | `6afb668e-...` | internal identity, used by edit URLs and point links |
| `StudentID` | `W101011` | public student number |
| `FullName` | `Support Indigy (IDG)` | full name with nickname appended |
| `MobilePhone`, `ParentPhone` | `0814349378`, `0955170824` | contact numbers |
| `School` | `PDS` / null | school name |
| `IsActive` | true/false | active vs inactive |
| `TerminateStatus` | `No` / `Yes` | termination flag |
| `ExpireDate`, `ExpireDateStr` | `2027-02-10T17:06:58.633`, `10/02/2027` | account expiry |
| `Modified`, `ModifiedBy`, `UpdateDateOrder` | `29/8/2026 20:28`, `Support Indigy` | audit trail |

2,695 students. `POST /admin/UserGroup/TerminateStudent` with `ID` = GUID sets IsActive=false / TerminateStatus=Yes / ExpireDate.

### Course and enrollment

| Field | Example | Meaning |
|---|---|---|
| `ID` | 2258 | course id |
| `Name`, `Cycle` | `ACT Science PPP (Aug - Oct 2026)`, `07 Aug 2026 - 03 Oct 2026` | display |
| `Start`, `End` | `2026-08-07T00:00:00` | cycle window; drives `CycleStatus` On/Off |
| `StatusInt`, `Status` | 2 / `Inactive` | 1 = Active, 2 = Inactive; toggled via `POST /admin/Course/ChangeStatus` |
| `Teacher` | `Pi Johm` | assigned administrator (select2 `TEACHER_ID`) |
| campaigns | `Enrollment` + `Attendance[]` + `Other[]` | campaign associations; attendance campaigns one per class |
| `LIMIT_POINTS_PARTICIPATION` | blank or number | per-class participation point cap; blank = unlimited |

Enrollment rows expose enrolled student, `By` (admin who added), `Date`. Add via `POST /admin/Course/AddStudent` (`ID` = student GUID, `courseID`), import via multipart `POST /admin/Course/ImportEnrollment`; template `/admin/Templates/Enrollment.xlsx`. 205 courses total.

### Campaign (point rules)

| Field | Example | Meaning |
|---|---|---|
| `ID`, `Code` | 67, `C0066` | internal id and display code |
| `Name` | `Class Attendance 1` | campaign name |
| `Type`, `TypeName` | 1 / `Attendance` | 1 = Attendance, 2 = Enrollment, 3 = Normal, 4 = Specify Course |
| `Point` | 10 | award size |
| `Limit` | 1 or null | cap per recipient; null = unlimited |
| `Active` | true | enabled flag (`IS_ACTIVE` checkbox) |

216 campaigns; 21 are Attendance type. The attendance campaigns are shared templates across courses — campaign 67 ("Class Attendance 1") has 2,184 award recipients across all courses. The per-class `Limit` is what prevents multiple awards per student per class.

### Class attendance session and check-in

| Entity | Fields | Notes |
|---|---|---|
| Session search | `ID`, `CourseName`, `Cycle`, `Enrolled`, `StartDate`, `EndDate` | 53 courses in this view |
| Session detail | `dID`, `dName`, `dStatus`, `dCampaingID` | `dID` = 20086, campaign 67; `dStatus` observed empty |
| Roster row | `StudentID` (GUID), `StudentImg`, `StudentName`, `StudentNickName`, `StudentSchool`, `StudentCheckIn` (bool), `StudentPPoint` (int), `StudentGivePoint` (bool) | check-in state and point eligibility are server-computed |

Check-in state is produced by student QR scans; the teacher page has no manual toggle. `StudentGivePoint` gates the visible `+` award button.

### Point ledger, adjustment, and balance

| Entity | Fields | Notes |
|---|---|---|
| Balance | `UserID` (GUID), `StudentID` (W-id), `Fullname`, `Nickname`, `CurrentPoint` | 2,695 students |
| Movement | `Date`, `StudentID`, `Fullname`, `Nickname`, `Campaign`, `Course`, `Description`, `Point` (signed), `IsAdjusted` (Yes/No) | 28,386 entries; full audit log |
| Adjustment batch | `ID`, `Reason`, `Point` (signed), `User` (recipient count), `ModifyBy`, `ModifyDate` | 124 batches; created via `/admin/Point/Create/{guid}` |

Corrections are recorded as new signed ledger rows flagged `IsAdjusted = Yes` (e.g. "Sorry You lost 20 points from ..."), not by deleting the original award. This preserves an append-only audit trail.

### Reward and redemption

| Entity | Fields | Notes |
|---|---|---|
| Reward | `RewardID`, `RewardName`, `RewardImage`, `PointRedeem`, `StartDate`, `EndDate`, `Status`, `CurrentRedeemed`, `Ordering` | 44 rewards; validity window and redemption count |
| Redemption | `RedemptionID`, `RedemptionDate`, `StudentID` (W-id), `FullName`, `RewardName`, `RedemptionPoint`, `Status`, `StatusDisplay`, `Reason`, `UserID` (staff GUID), `RewardID` | 4,284 redemptions |

Points spent are snapshotted as `RedemptionPoint` at redemption time. Staff identity (`UserID`) is recorded on the redemption, giving an audit trail for fulfilment.

## 3. State machines and business rules

`Course.StatusInt`: 1 = Active, 2 = Inactive (manual toggle). `CycleStatus`: On when today is inside Start/End, otherwise Off — independent of the manual flag.

`Campaign.Type`: 1 Attendance, 2 Enrollment, 3 Normal, 4 Specify Course. `Limit` caps awards per recipient; attendance limits apply per class. Blank = unlimited. `Active` disables a campaign without deleting its history.

`Student.IsActive` + `TerminateStatus` + `ExpireDate`: termination is an explicit administrative act with confirmation; expiry is a separate date dimension.

`Redemption.Status`: 1 = Redeemed (awaiting fulfilment, only selectable rows), 2 = Rejected (requires a remark), 3 = Delivered. All transitions go through `POST /admin/Redemption/ChangeRedemptStatus` with `RedemptionID[]`, `RedeemStatus`, and optional `remark`.

`QR`: `POST /admin/ClassAttendance/GetQRCode` returns `{ qrUrl, qrTime }`; the browser modal rotates the QR at TTL expiry and self-closes after 5 rotations. No persistent QR in Warwick.

`Permissions`: 10 fixed feature flags per role; Administrator = 10, Teacher = 5, Tester = 0. Navigation is filtered by role.

`Mutation protocol`: jQuery AJAX POST with SweetAlert confirm; tuple responses `{ Item1: bool, Item2: string }` for success/failure; Excel imports return per-row failure details. Audit fields (`CREATE_BY`, `UPDATE_BY`, dates) are maintained on role/admin/student records.

## 4. Search and mutation endpoint catalog

**Read/search (DataTables server-side POST):** `/admin/api/ClassAttendanceSearch`, `ClassAttendanceDetailSearch`, `ClassAttendanceStudentCheckInSearch`, `SearchCourseIndex`, `SearchCourseName`, `SearchCampaignIndex`, `SearchCampaignName`, `SearchCampaignPoint`, `UserGroupSearch`, `SearchStudent`, `RewardSearch`, `RewardRedemption`, `SearchSummaryPoint`, `SearchPointIndex`, `SearchPointAdjustmentIndex`, `PermisisonSearch` (site typo), `AdminSearch`.

**Mutations:** `/admin/Course/ChangeStatus`, `Course/Delete`, `Course/Import`, `Course/ImportEnrollment`, `Course/AddStudent`, `Campaign/ChangeStatus`, `Campaign/Delete`, `Campaign/Import`, `UserGroup/TerminateStudent`, `ClassAttendance/GetQRCode`, `ClassAttendance/AddParticipationPoint`, `Point/Create`, `Redemption/ChangeRedemptStatus`, `Home/Upload`.

**Templates:** `/admin/Templates/Course.xlsx`, `Enrollment.xlsx`, `Campaign.xlsx`, etc.

## 5. How the organisation operates the system

**Setup phase (admin):** create an Administrator account with a role; create Courses with teacher, image, cycle window, and campaigns; configure campaign rules (type, points, limit); import or create Students and enroll them into courses.

**Daily class operation (teacher):** open Class Attendance -> select course -> open the session -> click "QR Code for Check-In" -> students scan -> roster reflects check-ins live -> award participation points only where `StudentGivePoint` is true, bounded by the course per-class point limit.

**Rewards operation:** students redeem points into rewards; staff filter Redemption by status/date/reward, then Deliver (status 3) or Reject (status 2 with reason); exports support reconciliation.

**Correction and compliance:** point mistakes are corrected via manual adjustments (append-only signed ledger rows marked adjusted); students can be terminated; roles/permissions control feature access; audit fields and staff IDs on redemptions/adjustments provide accountability.

**Scale in one snapshot:** 205 courses, 53 active-attendance courses, 216 campaigns (21 attendance), 2,695 students, 28,386 point movements, 124 adjustment batches, 44 rewards, 4,284 redemptions, 86 admin accounts, 3 roles.

## 6. Operational weak points and implications for the local project

1. **Dual identity (GUID vs W-number)** forces lookups between the check-in API and the public student list; the local project has explicit student-ID resolution code for this reason.
2. **Campaign-as-session-key**: manual point awards reference the attendance campaign ID plus course ID, not the session row ID. Any local reimplementation must preserve that pairing (`AddParticipationPoint` with `attendanceID` = campaign id, `courseID` = course id).
3. **Shared campaign templates** mean per-course correctness depends on the `Limit` rule; the site does not expose per-course campaign instances in the campaign list.
4. **No check-in correction UI**: once a QR scan is recorded, the roster only shows a boolean; there is no admin toggle to fix false positives/negatives.
5. **Single-session auth**: one active staff session per account; a human login invalidates pooled sessions, which the local project handles with auth-conflict backoff.
6. **Append-only point ledger** with an `IsAdjusted` flag is the integrity mechanism for corrections — a useful model for the local idempotent check-in and give-points design.
7. **Audit visibility is partial**: role/admin/student/redemption records carry create/update metadata, but the check-in roster DTO exposes only a boolean and points — no check-in timestamp in that response.

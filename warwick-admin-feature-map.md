# Warwick HumanTix Admin — Live Site Feature Map

> Explored 2026-12-04 against `https://warwick.humantix.cloud/admin/` using the credentials in the project `.env`. Method: authenticated browser navigation, DOM/form inspection, and reading the site's own inline JavaScript. **Read-only:** no records were created, edited, deleted, checked in, redeemed, or awarded points.

## 1. Access and application shell

- **Login:** `/admin/` — email + password form ("Sign In", "Forgot Password?"), ASP.NET session cookie (`ASP.NET_SessionId`).
- **Landing:** `/admin/Home` — branding splash only (Warwick Institute logo and guideline image). No dashboard metrics or shortcuts despite being the default route.
- **Navigation:** hamburger toggle reveals a left sidebar:
  - Home -> `/admin/Home`
  - Class Attendance -> `/admin/ClassAttendance`
  - Courses -> `/admin/Course`
  - Campaigns -> `/admin/Campaign`
  - Student Profile -> `/admin/UserGroup`
  - Reward (group) -> Rewards `/admin/Reward`, Redemption `/admin/Redemption`, Points `/admin/Point`
  - Security (group) -> Role & Permission `/admin/RolePermission`, Administrator `/admin/Administrator`
- Menu visibility is role-driven (Administrator / Teacher / Tester).
- Stack: classic ASP.NET MVC + Razor, jQuery, Bootstrap admin theme, DataTables (server-side), Select2, font-awesome; data endpoints live under `/admin/api/...`.

## 2. Class Attendance — the check-in workflow

The central product flow is a three-level drill-down.

### 2.1 Course selector (`/admin/ClassAttendance`)

- Search box: "Type here to search" (`#keyword`).
- Columns: **Course Name**, **Cycle** (date range), **Enrolled** (count).
- Observed: 53 entries, 10 per page.
- Clicking a course cell (`td.clk`) navigates to the session list.

| Course | Cycle | Enrolled |
|---|---|---:|
| ACT Science PPP (Oct - Dec 2026) | 30 Oct 2026 - 05 Dec 2026 | 8 |
| BAScii Interview & Assessment (Oct - Dec 2026) | 22 Oct 2026 - 26 Dec 2026 | 12 |
| CU-ATS Chemistry PPP (Nov - Dec 2026) | 19 Nov 2026 - 19 Dec 2026 | 8 |

### 2.2 Session list (`/admin/ClassAttendance/Detail?id=2310`)

- Columns: **Class**, **Status**.
- Example course has 10 sessions named `Class Attendance 1` ... `Class Attendance 10`; status cells were blank in the inspected course.
- Clicking a row opens the session check-in page.

### 2.3 Session check-in (`/admin/ClassAttendance/StudentCheckIn?id=20086`)

- Roster is loaded server-side from `POST /admin/api/ClassAttendanceStudentCheckInSearch` with parameters `keyword`, `CourseCampaignID` (the check-in/session id), plus DataTables paging/sorting fields.
- Columns: avatar, **Name**, **Nickname**, **School**, **Checked in**, **Participation Points**, **Give Points**.
- `StudentCheckIn == true` renders a check icon; students check in by scanning the QR, not by a teacher-side toggle.
- `StudentGivePoint == true` renders a `+` button calling `GivePoint(studentID, attendanceID, courseID)`.

**QR generation and rotation:**

- Button `QR Code for Check-In` (`#qr_code`, `onclick="GetQR(20086)"`) calls `POST /admin/ClassAttendance/GetQRCode` with `id` = session check-in id.
- Response: `{ qrUrl, qrTime }` — a QR image URL and a TTL in seconds.
- The image is placed in `#myQRurl` inside `#qrModal`; the modal shows a 1-second countdown in `#myQRTimeOut`.
- When the countdown reaches zero, `GetQR(id)` is called again while the modal is open — the QR rotates automatically.
- A `round` counter closes the modal after 5 refresh rounds (`countReload = "5"`), so a displayed QR is never left running indefinitely.
- Closing the modal clears both intervals and re-enables the button.

**Give points:**

- `GivePoint(id, attendanceID, courseID)` opens `_confirmWithInt("Please fill point", "", true)` to collect an integer.
- Then `POST /admin/ClassAttendance/AddParticipationPoint` with `studentID`, `point`, `attendanceID`, `courseID`.
- Success re-draws the table; failure shows an alert with `result.Item2`.
- Observed session (ACT Science PPP, Class Attendance 1): 8 students, all with 0 participation points and no check-in marks at inspection time.

## 3. Courses (`/admin/Course`)

- **List:** 205 entries. Filters: Course Name (Select2, `/admin/api/SearchCourseName`), Start/End date range, Status (multi-select), Search, DataTable search box. Buttons: **Template**, **Import**, **Create**.
- **Columns:** Course Name, Cycle, Cycle Status (`On`/`Off`), Teacher, Status (`Active`/`Inactive`), Enrollment.
- **Row actions:** `ChangeStatus(id)` inline Active/Inactive toggle (`POST /admin/Course/ChangeStatus`), Enrollment link, Edit link (`/admin/Course/Edit/{id}`), Delete (`POST /admin/Course/Delete`).

### Course edit form (`/admin/Course/Edit/2258`)

| Field | Name | Type / notes |
|---|---|---|
| Status | `STATUS` | radio: Active (1) / Inactive (2) |
| Course Name * | `COURSE_NAME` | text |
| Course Detail | `COURSE_DETAIL` | textarea |
| Cycle Start * | `START_DATE` | `dd/mm/yyyy` |
| Cycle End * | `END_DATE` | `dd/mm/yyyy` |
| Image * | `file` | 1920x1280 px (3:2), png/jpg |
| Teacher * | `TEACHER_ID` | Select2, e.g. `Pi Johm(rattha8no@gmail.com)` |
| Enrollment Campaign | `Enrollment` | select, e.g. `Enrolled ACT Science PPP(C0196)` |
| Attendance Campaign | `Attendance[]` | multi-select, one per class, e.g. `Class Attendance 1(C0066)` ... `Class Attendance 10(C0075)` |
| Other Campaign | `Other[]` | multi-select |
| Limit of Participation Points | `LIMIT_POINTS_PARTICIPATION` | number, per class; blank = unlimited |

This is the glue between a course and its per-session attendance campaigns and point limits — the same objects the local project reads as course/session details.

### Enrollment page (`/admin/Course/Enrollment/2258`)

- Search Enrolled Student (Select2) + Search; Add Student (Select2) + **Add**; **Template**; **Import**.
- Table: **Enrolled Student**, **By**, **Date**.
- Observed: 7 students, e.g. `W240567 - Paramutt Rodboon (Payton)` added by `Sirapassorn Singsangvien` on `07/08/2026 14:52`.
- Import posts multipart `file` to `/admin/Course/Import`; template is `/admin/Templates/Course.xlsx`.

## 4. Campaigns (`/admin/Campaign`)

Campaigns define when and how points are awarded.

- **List:** 216 entries. Filters: Campaign Name (Select2), Type, Status (multi-select), Search; buttons **Template**, **Import**, **Create**.
- **Type filter values:** All, **Attendance**, **Enrollment**, **Normal**, **Specify Course**.
- **Columns:** Code, Campaign Name, Type, Points, Limit, Status, Give Points.
- Row actions: Edit (`/admin/Campaign/Edit/{id}`), Give Points (`/admin/Campaign/GivePointNormal/{id}`), status toggle, Delete.

### Campaign edit form (`/admin/Campaign/Edit/{id}`)

| Field | Name | Notes |
|---|---|---|
| Status | `IS_ACTIVE` | checkbox |
| Campaign Name * | `CAMPAIGN_NAME` | text |
| Type * | `TYPE1` | Attendance / Enrollment / Normal / Specify Course |
| Points * | `POINT` | number |
| Limit | `LIMIT` | number, blank = unlimited |

Observed examples:

| Code / name | Type | Points | Limit | Meaning |
|---|---|---:|---:|---|
| C0001 Joined Warwick Rewards | Normal | 10 | - | manual one-off award |
| C0002 Family Planning | Normal | 50 | 1 | manual award, once |
| C0005 Test Registration - SAT | Normal | 20 | - | manual award |
| (id 50) Enrolled ISE CU Portfolio | Enrollment | 25 | 1 | automatic on enrollment |
| (id 60) Enrolled Private Course 4 person 20 hrs. | Enrollment | 30 | 2 | automatic, capped |
| (id 67) Class Attendance 1 | Attendance | 10 | 1 | one award per class session |
| C0006...C0010 Registration campaigns | Normal | 20 | 1 | test-registration rewards |

### Give Points page (`/admin/Campaign/GivePointNormal/2`)

- Search Student + Search; Add Student + **Add**; **Template**; **Import**.
- Table: **Student**, **By**, **Date**.
- Observed: 509 recipients on "Joined Warwick Rewards", e.g. `W123456 - Adisak Seesom (Pee)` awarded `02/08/2026 12:12`.

## 5. Student Profile (`/admin/UserGroup`)

- **List:** 2,695 students. Filters: Status (All/Active/Inactive), search; buttons **Template**, **Import**, **Create**.
- **Columns:** Student ID, FullName, School, Mobile Phone, Parent Phone, Status, Terminate Status, Expired Date.
- **Edit form** (`/admin/UserGroup/Edit/{guid}`): Student ID, First Name EN, Last Name EN, Nick Name, Phone, Parent Phone, School; actions **Terminate**, **Submit**, **Cancel**.
- Example: `W101011 - Support Indigy (IDG)`, phone `081-434-9378`, parent `095-517-0824`, Terminate Status `No`, expires `10/02/2027`.

## 6. Rewards, Redemption, and Points

### 6.1 Rewards (`/admin/Reward`)

- **List:** 44 entries. Search box; **Create** button.
- **Columns:** Ordering, Reward Name, Reward Image, Point Redeem, Start Date, End Date, Status, Current Redeemed.
- Examples: "1 selection from vending machine 15 Baht" at 130/160/190/.../430 points, Active, 21/4/2021 - 31/12/2022, 15-25 redemptions each.
- **Edit form** (`/admin/Reward/Edit/13`): Status (Active), Reward Name, Description (rich-text editor with Insert Link / Insert Image / Insert Video, background/foreground color pickers), Start/End Date, Image (1024x1024 png/jpg), Point to Redeem, Ordering.

### 6.2 Reward Redemption (`/admin/Redemption`)

- **Filters:** Reward Name, Status (multi-select), Name, Redeemed Date From/To (`dd/mm/yyyy`), DataTable search.
- **Actions:** **Export**, **Deliver** (`#deliver`, teal), **Reject** (`#reject`, warning); `SelectAll` checkbox plus per-row `Red_<id>` / `De_<id>` checkboxes.
- **Columns:** checkbox, Redemption ID, Redeemed Date/Time, Student ID, Full Name, Reward Name, Points, Status, Reason.
- **Statuses seen:** `Redeemed` (awaiting fulfilment) and `Delivered`.
- **Volume:** 4,284 entries. Latest: `4284`, 04/12/2026 10:26:27, `W260252` Tapanee Tesprateep (Latte), KAMU Voucher 100 Baht, 300 points, Redeemed.

### 6.3 Points (`/admin/Point`)

- **Student balance list:** 2,695 students; Student filter, Search, **Points Movement**, **Points Adjustment**, **Export**; per-row links to Create (adjustment) and Movement for that student.
- Columns: Student ID, Fullname, Nickname, Current Points.

**Points Movement** (`/admin/Point/PointMovement`):

- Filters: Student, Campaign Name, Course Name, Date From/To, Adjusted (All/Yes/No); **Search**, **Export**.
- Columns: Date, Student ID, Fullname, Nickname, Campaign, Course, Description, Points (signed `+N`/`-N`), Adjusted.
- Descriptions are human-readable, e.g. "Congratulations! You got 50 points from Enrolled SAT Math Beginner [SAT Math Beginner]", "Sorry You lost 20 points from ..." (Adjusted = Yes).

**Points Adjustment** (`/admin/Point/PointAdjustment`):

- 124 records. Filters: Reason, Date From/To; **Search**, **Create**.
- Columns: Reason, Points, Total User, Modified By, Modified Date.
- Reasons include campaign-derived entries ("Class Attendance 3 [SAT Math Advanced C2/2024]", +10) and free-text manual reasons ("Bad behavior", -100; "Beautiful", +50).

**Adjustment create** (`/admin/Point/Create/{studentGuid}`): Reason *, Points * (number, signed), Student * (select).

## 7. Security

### 7.1 Role & Permission (`/admin/RolePermission`)

- 3 roles; search, Create, Edit.
- Columns: Role Name, Permission (count), Modified By, Modified Date.

| Role | Permissions | Modified by | Date |
|---|---:|---|---|
| Administrator | 10 | Donut TC | 25/11/2023 10:48 |
| Teacher | 5 | Waranya Chaiwinij | 1/3/2021 23:17 |
| Tester | 0 | waraporn meesat | 16/2/2021 17:50 |

- Edit form (`/admin/RolePermission/Edit/{id}`): Role Name + 10 permission checkboxes: Home, Class Attendance, Course, Campaigns, Student Profile, Reward & Redemption / Rewards, Reward & Redemption / Redemption, Points Movement, Security / Role & Permission, Security / Administration.

### 7.2 Administrator (`/admin/Administrator`)

- 86 accounts; search, Create, Edit.
- Columns: Role, Email, Modified By, Modified Date.
- Edit form (`/admin/Administrator/Edit/{guid}`): Email, Full Name, Role (Administrator / Teacher / Tester).

## 8. Cross-cutting behaviour

- **DataTables** with server-side paging/search on most lists; default 10 rows/page; inline row click navigation via `td.clk` / `clk_td`.
- **Select2** comboboxes backed by AJAX search endpoints, e.g. `/admin/api/SearchCourseName`.
- **Excel workflows**: `/admin/Templates/{Course,Campaign,Student,...}.xlsx` downloads and multipart uploads to `/admin/{Course,Campaign,UserGroup,...}/Import`.
- **Mutations** are jQuery AJAX POSTs with a Bootstrap confirm dialogue; status toggles are inline Active/Inactive controls.
- **Scale observed:** 53 attendance courses, 205 courses, 216 campaigns, 2,695 students, 44 rewards, 4,284 redemptions, 124 point adjustments, 86 admin accounts, 3 roles.
- **Single staff session per login:** signing in as an administrator here can invalidate sessions held by the command center session pool; the app treats that as `ErrAuthConflict` and backs off rather than fighting for the session.

## 9. Gaps and notable findings

1. `/admin/Home` has no functional content — branding only.
2. The student-facing URL referenced in the local project, `/Student/Checkin?attendanceId=...`, returns **404** on the live site; it is not deployed (or has moved).
3. The teacher check-in page exposes no manual toggle — check-in state is produced by student QR scans; the admin page is a live roster view plus an authorised points-award control.
4. QR images are regenerated server-side on a countdown and the modal self-closes after 5 rotations; there is no persistent QR screen in Warwick itself. This is the gap the local command center fills with its always-on QR rooms.
5. Points can be granted through three distinct paths: campaign-driven (Normal/Enrollment/Attendance/Specify Course), per-session `AddParticipationPoint`, and manual point adjustments (`/admin/Point/Create/...`).

## 10. Relation to the local project

- Warwick owns all authoritative data: courses, sessions, rosters, check-ins, QR tokens, points, rewards, and redemptions.
- The local command center mirrors the **Class Attendance** flow (courses -> sessions -> check-in detail), adds persistent QR rooms and realtime WebSocket updates, and offers derived attendance/absence reporting — none of which exist in the Warwick admin UI.
- Local config targeting this site: base `https://warwick.humantix.cloud`, QR endpoint `/admin/ClassAttendance/GetQRCode`, login `/admin/`, and a Warwick `UserID` used for course queries.

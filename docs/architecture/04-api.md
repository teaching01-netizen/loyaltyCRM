# 04 API

REST over JSON, one version prefix, problem details for errors, SSE for the room. Read [02-backend.md](02-backend.md) for the handler conventions this assumes.

## 1. Conventions

- Base path `/api/v1`. The version is in the path, not a header: it is visible in a log and in a browser network panel, which is where it will be needed.
- JSON in, JSON out. `Content-Type: application/json; charset=utf-8`.
- Field names are `snake_case` on the wire, matching the Warwick documents so the import and the humans reading both use one vocabulary. The Go structs map them with tags, and the TypeScript DTOs mirror them exactly.
- Instants are RFC 3339 with an offset (`2026-08-08T09:14:00+07:00`). Dates are `YYYY-MM-DD`. No epoch integers.
- Identifiers: internal UUIDs are never sent to the client unless they are the client's key for a resource (`student_id`). Display identifiers (`wcode`) travel alongside.
- Every response carries `X-Request-Id`.
- Mutations require `X-CSRF-Token`. Retry safety is per action, not a global header: check-in is idempotent by its unique constraint; bulk actions take a client `operation_id` with a server receipt (`409 CONFLICT` on the same id with a different payload); awards are additive and reversed by a correction (see 02-backend §8).
- Pagination is cursor-based where a list can grow (`before`/`after` plus `limit`), and unbounded where it cannot (courses, classes, roster). 53 courses do not paginate; a ledger does.
- Every response body is declared in `internal/httpapi/wire.go`, one type per payload, and a handler encodes a type from there rather than building a map. A test reads `web/src/shared/api/types.ts` and fails when a key the client declares is not on the wire: that is how the staff role select came to submit an empty role id, and the absence row came to promise a `checked_in` the server never sent.

## 2. Errors

`application/problem+json`, RFC 9457 shape, plus a stable `code`.

```json
{
  "type": "https://checkin.local/errors/limit-reached",
  "title": "Limit reached",
  "status": 409,
  "code": "LIMIT_REACHED",
  "detail": "Limit reached for this class.",
  "instance": "01J8Z3K2Q9W7",
  "fields": null
}
```

The UI renders `detail` inline, verbatim. That is why the backend owns this copy and why it is written for a person. Codes the client branches on:

| Code | Status | Where the UI puts it |
|---|---|---|
| `VALIDATION` | 422 | Per-field, from `fields` |
| `UNAUTHENTICATED` | 401 | Redirect to `/login?next=` |
| `FORBIDDEN` | 403 | Inline, no redirect |
| `NOT_FOUND` | 404 | The route's error state |
| `LIMIT_REACHED` | 409 | In the roster row |
| `ALREADY_AWARDED` | 409 | In the roster row |
| `SESSION_CLOSED` | 409 | The award sheet, with a close action |
| `QR_EXPIRED` | 410 | The student sheet |
| `ALREADY_CHECKED_IN` | 409 | The student sheet, informational |
| `NOT_ENROLLED` | 403 | The student sheet |
| `IDEMPOTENCY_MISMATCH` | 409 | A toast; the client built a bad request |
| `RATE_LIMITED` | 429 | The login form, with a wait hint |
| `INTERNAL` | 500 | The route's error state, with the request id |

## 3. Auth

### `POST /api/v1/auth/login`

```json
{ "email": "teacher@warwick.ac.th", "password": "..." }
```

`200` with `Set-Cookie: sid=...; HttpOnly; SameSite=Lax`, `Set-Cookie: csrf=...; SameSite=Lax`, and the `me` body below, so a form can use the account without a second request.
`401 UNAUTHENTICATED` with `detail: "That email and password do not match."` (one message for both cases, deliberately).
`429 RATE_LIMITED` with `Retry-After`.

### `POST /api/v1/auth/logout`

`204`. Deletes the session row and both cookies.

### `GET /api/v1/auth/me`

```json
{
  "user_id": "…",
  "email": "teacher@warwick.ac.th",
  "full_name": "Waranya Chaiwinij",
  "role": "teacher",
  "csrf_token": "…"
}
```

The CSRF token is returned here as well as in the cookie, so a client that cannot read the cookie (a test, a non-browser) still has a path. The client uses the cookie.

## 4. Courses

### `GET /api/v1/courses?q=&limit=`

```json
{
  "courses": [
    {
      "course_id": 2310,
      "name": "ACT Science PPP (Oct - Dec 2026)",
      "cycle_start": "2026-10-30",
      "cycle_end": "2026-12-05",
      "enrolled": 8,
      "teacher": { "user_id": "…", "full_name": "Pi Johm" },
      "cycle_state": "in_cycle",
      "live_session_id": 42,
      "next_session_id": 43
    }
  ]
}
```

`cycle_state` is `in_cycle | ended | upcoming`, computed server-side so every client agrees and no one recomputes it against a different clock. `live_session_id` is what makes the course row's `Open room` action a single tap.

`q` matches course name, with `pg_trgm`. `limit` defaults to 200 and is capped at 500. There is no offset.

### `GET /api/v1/courses/{courseId}`

Course detail plus its sessions:

```json
{
  "course_id": 2310,
  "name": "ACT Science PPP (Oct - Dec 2026)",
  "detail": "…",
  "image_url": "…",
  "cycle_start": "2026-10-30",
  "cycle_end": "2026-12-05",
  "limit_participation_points": 10,
  "sessions": [
    { "session_id": 42, "seq": 1, "name": "Class Attendance 1", "status": "live",
      "starts_at": "2026-10-30T09:00:00+07:00", "checked_in": 11, "enrolled": 18 }
  ]
}
```

## 5. The room

### `GET /api/v1/sessions/{sessionId}`

The whole room in one call: session, course, QR state, roster.

```json
{
  "session": {
    "session_id": 42,
    "course_id": 2310,
    "course_name": "ACT Science PPP (Oct - Dec 2026)",
    "seq": 3,
    "name": "Class Attendance 3",
    "status": "live",
    "campaign": { "campaign_id": 67, "points": 10, "limit_per_student": 1 },
    "limit_participation_points": 10,
    "checked_in": 11,
    "enrolled": 18
  },
  "qr": {
    "rotation": 2,
    "svg": "<svg …>",
    "token": "…",
    "issued_at": "2026-10-30T09:12:00+07:00",
    "expires_at": "2026-10-30T09:12:45+07:00",
    "rotations_remaining": 3
  },
  "roster": [
    {
      "student_id": "…",
      "wcode": "W240567",
      "full_name": "Payton Rodboon",
      "nickname": "Payton",
      "school": "PDS",
      "avatar_url": "…",
      "checked_in": false,
      "checkin_source": null,
      "points_awarded": 0,
      "can_award": true
    }
  ]
}
```

The SVG is inlined in the payload because the room must paint the code in the frame it will occupy, with no second request. It is a few kilobytes, it is cached server-side per rotation, and it is the one place where inlining beats fetching.

### `POST /api/v1/sessions/{sessionId}/open`

Opens the room: sets `status = 'live'`, issues rotation 0, starts the cycle. Idempotent: opening a live room returns the current state with `200` instead of `201`.

### `POST /api/v1/sessions/{sessionId}/close`

`204`. Sets `status = 'closed'`, records `closed_by` and `closed_at`, invalidates every outstanding token for the session.

### `POST /api/v1/sessions/{sessionId}/qr/rotate`

Issues the next rotation. Returns the same `qr` object. Called by the client when the TTL drains, and by the server's own scheduler so a projector left alone keeps a live code.

`409 QR_CYCLE_EXHAUSTED` when `rotations_remaining` hits zero. That is the design's honest end state: the panel shows `This code has finished its cycle` and a `Start a new code` button, which calls `POST /qr/restart` and resets the cycle counter with an audit row.

### `GET /api/v1/sessions/{sessionId}/stream`

SSE. `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`. Honours `Last-Event-ID`.

Events:

```
event: checkin
id: 1041
data: {"student_id":"…","wcode":"W240567","checked_in_at":"…","source":"qr","checked_in":12,"enrolled":18}

event: qr
id: 1042
data: {"rotation":3,"svg":"…","expires_at":"…","rotations_remaining":2}

event: session
id: 1043
data: {"status":"closed","closed_by":"…"}

event: ping
data: {}
```

The client patches its cache from these, which is what makes the 240ms settle possible without a refetch.

## 6. Points

### `POST /api/v1/sessions/{sessionId}/awards`

```json
{ "student_id": "…", "points": 10 }
```

`201`:

```json
{ "student_id": "…", "points": 10, "balance": 130 }
```

The row's own state — `can_award`, `points_awarded` — comes from the room, which computes eligibility from the same rule the award checks.

`409 LIMIT_REACHED` / `ALREADY_AWARDED` / `SESSION_CLOSED` with user copy. The row shows `detail` inline, so the backend's sentence is what a teacher reads.

### `POST /api/v1/awards/{entryId}/correct`

```json
{ "reason": "Awarded to the wrong student" }
```

Writes a correction row that reverses the original entry in full (the server reads its amount; there is no caller-named `points`). `201` with the resulting balance. The reason is required: a correction with no reason is an audit hole, and the design's ledger view shows it.

### `GET /api/v1/students/{studentId}/ledger?month=2026-08`

```json
{
  "student": { "student_id": "…", "wcode": "W240567", "full_name": "Payton Rodboon", "balance": 130 },
  "months": ["2026-08", "2026-07", "2026-06", "2026-05", "2026-04", "2026-03"],
  "entries": [
    {
      "entry_id": 9021,
      "at": "2026-08-08T09:14:00+07:00",
      "points": 10,
      "origin": "class",
      "description": "Class attendance: Class Attendance 3",
      "campaign_name": "Class Attendance 3",
      "course_name": "ACT Science PPP",
      "reward_name": null,
      "corrects_entry_id": null
    }
  ],
  "total": 130
}
```

`months` is computed server-side: the current month and the previous five, in Bangkok time. The client renders it as the segmented control and does not do its own date maths.

### `POST /api/v1/students/{studentId}/adjustments`

Manual adjustment, the third origin.

```json
{ "points": -100, "reason": "Bad behavior" }
```

`201`. Writes `origin = 'adjustment'` with the reason as the description, and an audit row.

### `POST /api/v1/campaigns/{campaignId}/awards`

Give Points: one campaign's points to a list of students. It needs `campaign`, the permission the Campaigns screen and its row action are reached by; `point` is the manual-adjustment surface, which is a different act.

```json
{ "student_ids": ["…", "…"] }
```

`200`:

```json
{
  "awarded": ["…"],
  "failed": [{ "id": "…", "code": "ALREADY_AWARDED", "detail": "This student already has these points." }]
}
```

Each student is one ledger row, locked and checked on its own, so a partial failure is reported per student rather than rolled back. The amount is the campaign's, never the request's, and an attendance campaign refuses with `409 CONFLICT` because its points are awarded by a class check-in.

## 7. Check-in (student surface)

A student is not a staff member with fewer permissions. A student capability is
stored as the SHA-256 of the token in the cookie, never as the token itself, and
comes in two kinds. A **scan** lasts 30 minutes and is fixed: using it does not
extend it. A **login** is remembered on the device for 180 days, renewed on use at
most once an hour, and capped at five years absolute. The cookie is `HttpOnly`,
`SameSite=Lax`, `Secure` outside development, and is re-issued with the new expiry
when a login renews. That capability reaches only the routes below: it returns
`401` on every staff route, and a staff session returns `401` here.

| Route | Body | Returns |
|---|---|---|
| `POST /checkin/{token}/identify` | `{wcode}` | 200, sets `student_sid`. `409 SESSION_CLOSED`, `403 NOT_ENROLLED`, `403 STUDENT_TERMINATED` |
| `POST /checkin/{token}/scan` | none | 201. The number comes from the session, not the body, so a scan belongs to the person holding the phone |
| `GET /checkin/{token}/rewards` | none | `{balance, rewards[]}`, each with `redeemed` and `insufficient_point` |
| `POST /checkin/{token}/redeem` | `{reward_id}` | 201 `{redemption_id, points, balance}`. `409 INSUFFICIENT_POINTS` |
| `DELETE /checkin/{token}/redemptions/{id}` | none | 200 `{balance}`. `404` for another student's row, so ids cannot be enumerated |
| `GET /checkin/{token}/me` | none | `{student, months, month, entries[], bag[]}` |
| `POST /checkin/{token}/signout` | none | 204, clears the cookie |

A cancellation is a correction, not a delete: it appends a positive row pointing at
the exact spend row, and the ledger still shows both. `0008_redemption_link` added
`redemption_id` to the ledger for that reason; rows written before it fall back to
matching student and reward, which is all history can say.

### `GET /api/v1/checkin/{token}`

Public. Resolves a QR token to what the student needs to see.

```json
{
  "valid": true,
  "course_name": "ACT Science PPP",
  "session_name": "Class Attendance 3",
  "expires_at": "2026-10-30T09:12:45+07:00",
  "student": null
}
```

`410 QR_EXPIRED` with `detail: "This code has expired. Ask your teacher for a new one."` when the token is stale. `400 INVALID_TOKEN` when it is malformed.

`student` is populated when a student session cookie is present, so the sheet can greet them and skip the W-code step.

### `POST /api/v1/checkin/{token}/identify`

```json
{ "wcode": "W240567" }
```

Verifies the W-code is enrolled in the session's course, then issues a short-lived student session cookie scoped to that session.

`403 NOT_ENROLLED` with `detail: "You are not enrolled in this class."`

### `POST /api/v1/checkin/{token}`

```json
{ "wcode": "W240567" }
```

Or with the student session cookie and no body.

`201`:

```json
{
  "checked_in": true,
  "already": false,
  "student": { "wcode": "W240567", "full_name": "Payton Rodboon" },
  "points": { "awarded": 10, "balance": 130, "campaign_name": "Class Attendance 3" }
}
```

`409 ALREADY_CHECKED_IN` returns `already: true` with `200` instead, so a double tap is silent and the student sees the points moment once.

The points are awarded by the check-in itself when the session's campaign is an attendance campaign with `limit_per_student = 1`, which is the documented behaviour of the Warwick system: scanning is what earns the class points. If the campaign is configured differently, the check-in returns `points: null` and the teacher awards manually.

## 8. Absences

### `GET /api/v1/sessions/{sessionId}/absences`

```json
{
  "session_id": 42,
  "enrolled": 18,
  "checked_in": 11,
  "attendance_rate": 0.611,
  "absent": [
    { "student_id": "…", "wcode": "W240567", "full_name": "Payton Rodboon",
      "school": "PDS", "note": null, "notified": false }
  ]
}
```

### `POST /api/v1/sessions/{sessionId}/checkins/manual`

```json
{ "student_id": "…", "note": "Arrived late, scanner would not focus" }
```

Creates a `checkins` row with `source = 'manual'` and the note. This is the capability the Warwick system lacked, and it is now ours to offer. `409 ALREADY_CHECKED_IN` if there is one.

### `PUT /api/v1/sessions/{sessionId}/absences/{studentId}`

```json
{ "note": "Called in sick" }
```

Upserts an absence note. A note is an annotation on an absence, not a check-in, and the design keeps those two visibly different.

### `GET /api/v1/sessions/{sessionId}/absences.csv`

`text/csv`, streamed. Columns: wcode, full_name, school, checked_in_at, source, note. No export service, no job, no storage.

## 9. Rewards and redemption

### `GET /api/v1/rewards?q=`

```json
{
  "rewards": [
    { "reward_id": 44, "name": "KAMU Voucher 100 Baht", "points": 300,
      "image_url": "…", "starts_on": "2026-01-01", "ends_on": "2026-12-31",
      "is_active": true, "redeemed": 21, "state": "live" }
  ]
}
```

`state` is `live | upcoming | ended | inactive`, computed server-side for the same reason `cycle_state` is.

### `GET /api/v1/redemptions?status=awaiting&reward_id=&q=&after=`

Cursor paginated, oldest first by default, because the queue is worked from the front.

```json
{
  "redemptions": [
    { "redemption_id": 4284, "at": "2026-12-04T10:26:27+07:00",
      "student": { "student_id": "…", "wcode": "W260252", "full_name": "Tapanee Tesprateep" },
      "reward": { "reward_id": 44, "name": "KAMU Voucher 100 Baht" },
      "points": 300, "status": "awaiting", "age_hours": 51, "reason": null }
  ],
  "next_cursor": "eyJpZCI6NDI4NH0"
}
```

### `POST /api/v1/redemptions/deliver`

```json
{ "redemption_ids": [4284, 4285, 4286] }
```

Bulk, and it reports partial success rather than failing as a whole, because the design requires the failed rows to stay selected.

```json
{
  "delivered": [4284, 4285],
  "failed": [ { "redemption_id": 4286, "code": "NOT_AWAITING",
                "detail": "This redemption was already delivered." } ]
}
```

`200` even with failures: the request succeeded, some rows did not. A `207` would be more precise and less useful to a client.

### `POST /api/v1/redemptions/{id}/reject`

```json
{ "reason": "Voucher out of stock" }
```

`422 VALIDATION` when the reason is under 3 characters, matching the database constraint.

### `POST /api/v1/redemptions`

Student-initiated, on the student surface.

```json
{ "reward_id": 44 }
```

`201` and a `redemption` row plus a `points_ledger` entry with `origin = 'redemption'` and a negative `points`. `409 INSUFFICIENT_POINTS` and `409 REWARD_UNAVAILABLE` are the two failures, and both carry copy the student sheet shows.

## 10. Reference data

### `GET /api/v1/reference/students?q=`

Search by W-code, name or nickname. Returns at most 20, with the W-code always present, because the design's rule is that a mistyped name must not select the wrong student.

```json
{ "students": [ { "student_id": "…", "wcode": "W240567", "full_name": "Payton Rodboon",
                  "nickname": "Payton", "school": "PDS" } ] }
```

### `GET /api/v1/health`

`{ "status": "ok", "version": "1.4.2", "database": "ok", "uptime_s": 8412 }`

## 11. What is not in the API

- No `DELETE` on points, check-ins or redemptions. Corrections and status changes only.
- No endpoint that returns a student's GUID to a surface that shows names only. The UUID is the key, the W-code is the identity.
- No bulk award endpoint. An award is one student at a time, because the design's whole point is that the teacher looks at each row.
- No endpoint that lists all students. 2,695 rows is a report, not a screen, and search is the interface.
- No webhook surface. Nothing external consumes this.

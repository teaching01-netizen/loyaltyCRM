# 03 UX Taste

Flows, state machines, timing budgets, failure handling, bilingual copy, accessibility. The UI doc says how it looks; this one says how it behaves when the room is full and the wifi is not.

## 1. Who is actually using this

| Role | Where | Hands | Time per action | Failure cost |
|---|---|---|---|---|
| Teacher | Standing at the front, projecting | One, holding a phone | 3 seconds | 18 students wait |
| Coordinator | Desk, second monitor | Two, keyboard | 30 seconds | A wrong award or a missed enrolment |
| Student | Corridor or classroom, phone in LINE | One thumb | 10 seconds | A lost check-in and a support message |
| Front-desk staff | Desk, queue in front | Two, interrupted | 15 seconds, often abandoned | A student leaves without their reward |

Design consequence: the teacher path must survive being interrupted mid-action and must never require typing. The coordinator path must survive a wrong click. The student path must survive a bad camera and a slow network.

## 2. The three flows that matter

### 2.1 Open a room (teacher, 2 taps, under 6 seconds)

`Courses` -> `Open room` -> QR is up.

The old path was three taps and a sessions screen that existed only to be passed through. The course row's primary action now opens the current or next session directly. The class list is a disclosure on the same row, for when someone genuinely wants class 7 of 10.

- The last opened course is offered first, above search, as one row: `Continue: ACT Science PPP, Class Attendance 3`.
- The QR must be visible before the teacher looks up at the projector. Budget: route change 100ms, first paint with a skeleton QR frame, code fetched and drawn under 1.5 seconds on school wifi. The frame never collapses while loading; the code appears inside the frame it will occupy.
- If the code fetch fails, the frame shows `Code could not load` with `Try again` and a secondary `Show code for typing` that uses the short-code endpoint if one exists. If no fallback exists, the panel says so plainly: `No fallback code available. Check the connection.`

### 2.2 A scan lands (student acts, teacher sees)

1. Student scans. The server verifies the token and records the check-in.
2. The room receives the event over the socket.
3. The student's ring fills with a check over 240ms, the counter ticks, and the name fades from ink to muted. Nothing moves position.
4. If the student was not on the roster, an `Unrecognised scan` line appears in a quiet strip under the roster: `W999999 scanned but is not enrolled in this class.` It stays until dismissed.

- Duplicate scans are silent. The row is already settled; there is nothing to say.
- If the socket is down, the roster falls back to a 10 second poll and the connection chip says `Updating every 10s`. The teacher is never told a technical fact.
- A scan that arrives 40 seconds late still applies. Order is by event time, not arrival.
- **This is the product's one moment of delight.** It is also the only place anything animates without being caused by the user's own hand, and it is 240ms long. Everything else stays still so this reads.

### 2.3 Award points (teacher, mid-class, 2 taps plus a confirm)

- The `+` appears only where `StudentGivePoint` is true. Where it is false the row shows why in place: `Limit reached` or `Already awarded`.
- The sheet pre-fills the campaign's point value. The stepper's max is the course's `LIMIT_POINTS_PARTICIPATION` when set; when blank, the max is 100 with a note `No class limit set`.
- The sheet springs up from the bottom, is grabbable, and can be dragged down to dismiss. If the teacher catches it mid-flight it follows the finger, because the class is waiting and the teacher changed their mind.
- Confirming is optimistic: the row shows `Awarding 10` immediately, then `Awarded 10` with a 4 second `Undo`. Undo issues a correction, never a delete, matching the append-only ledger the data model describes.
- If the server rejects, the row reverts and shows the server's message inline under the name, in the row, not a toast.
- Critically: `attendanceID` must be the attendance campaign id and `courseID` the course id, per the data model. The UI never exposes those, but the confirm payload must be tested against that pairing, because it is the documented trap.

## 3. State machines

### 3.1 QRPanel

```
idle -> fetching -> rotating -> (expiring) -> rotating
                        |                        |
                        +-> failed -> retrying --+
                        |
                        +-> cycle_exhausted -> idle (needs explicit restart)
offline -> (socket/poll loss) -> stale marker on the code, rotation continues if fetch succeeds
```

Rules: `cycle_exhausted` never auto-restarts. A code that keeps rotating forever is how a stale session stays open after the class ended. `failed` retries three times with backoff, then stops and shows the terminal state with a manual retry.

### 3.2 StudentRow

```
unknown -> not_in -> scanning -> in
              |          |
              |          +-> scan_rejected (not enrolled / expired code)
              +-> ineligible_points
in -> awarding -> awarded | award_failed
```

`in` is terminal for the session. `scan_rejected` returns to `not_in` after the strip message is dismissed. `not_in` and `in` differ by the ring, the check, and ink weight. Nothing else.

### 3.3 Redemption

```
awaiting -> delivering -> delivered
    |            |
    |            +-> deliver_failed (reverts to awaiting, reason inline)
    +-> rejecting -> rejected (reason required, min 4 characters)
```

No bulk action is allowed to partially succeed silently. A bulk of 20 that lands 18 shows `18 delivered, 2 failed` and keeps the 2 selected.

### 3.4 Check-in sheet (student)

```
idle -> submitting -> accepted -> points_revealed -> done
           |
           +-> expired | not_enrolled | already_checked_in | network_error
```

Every failure has its own copy and its own next step. `network_error` offers `Try again` and keeps the token; the others clear it.

## 4. Timing budget

| Interaction | Target | Ceiling | Felt as |
|---|---|---|---|
| Route change paint | 100ms | 200ms | Instant |
| Button press feedback | same frame | 16ms | Direct |
| QR first draw after `Open room` | 1.2s | 2s | Tolerable |
| Scan landing (ring, check, counter) | 240ms | 320ms | Confirmation, not decoration |
| Points award optimistic state | immediate | 50ms | Instant |
| Points award server confirm | 600ms | 1.5s | Fine if optimistic |
| Search results while typing | 200ms debounce, 400ms render | 800ms | Fine |
| Bulk deliver of 20 | 3s | 8s | Progress with a count, not a spinner |

Anything over the ceiling gets a progress affordance with a count, not a spinner. And nothing in the product has a fixed animation duration: motion is a spring, so a longer distance takes longer and an interruption costs nothing.

## 5. Failure matrix

| Failure | What the user sees | Recovery |
|---|---|---|
| Session expired mid-class | Banner: `Your session ended. This view is read-only.` Actions disabled, roster still readable | `Sign in again` |
| QR fetch fails | Code frame: `Code could not load` | `Try again`, `Show code for typing` |
| Stream drops | Connection chip: `Updating every 10s` | Automatic; chip returns to `Live` |
| Stream drops and polling fails | Persistent banner: `Not updating. Last update 14:32.` | `Retry` |
| Award rejected (limit) | Row inline: `Limit reached for this class` | Row returns to `in` |
| Redemption rejected by server | Inline under the row, selection kept | Fix the reason, retry |
| Server 500 | `Something on our side failed.` Never surface a stack trace | `Retry`, then `Copy reference` with the request id |
| Invalid or expired QR token | Student: `This code is no longer valid. Ask your teacher for a new one.` | Dismiss |
| Offline while awarding | Queued with a visible queue count, applied on reconnect, each queued award named in a review list before send | `Review 3 queued` |

The last row is the only place the product may queue a write. Check-ins are never queued: a check-in is the record, and a record written from a stale offline queue is worse than a check-in that failed visibly.

## 6. Copy

Voice: a competent colleague. Short sentences, no exclamation marks, no cheerleading, no blame. Warwick's own ledger copy (`Congratulations! You got 50 points from ...`) is displayed verbatim where it is data, but never written by us.

### Bilingual policy

- Staff surfaces: English primary. Thai strings available for every label, message and error, shipped in the same component, not a separate build.
- Student surface: Thai primary, English secondary beneath in `--text-sm` `--muted`. LINE's audience is Thai students and the current client already returns `MessageAlt` in Thai.
- Never mix languages inside one sentence except for proper nouns and identifiers (`Class Attendance 3`, `W240567`).
- Errors are written once, in both languages, by a human, and reviewed by a Thai speaker. No machine translation shipped.

### String examples

| Context | Thai | English |
|---|---|---|
| Room empty state | ยังไม่มีการเช็คอิน | No check-ins yet |
| QR expired | โค้ดหมดอายุแล้ว ขอโค้ดใหม่จากครู | This code has expired. Ask your teacher for a new one. |
| Award success | ให้ 10 คะแนนแล้ว | 10 points awarded |
| Limit reached | ครบจำนวนคะแนนของคลาสนี้แล้ว | Limit reached for this class |
| Offline | ออฟไลน์ 3 รายการรอส่ง | Offline. 3 items waiting to send. |
| Not enrolled | คุณไม่ได้ลงทะเบียนในคลาสนี้ | You are not enrolled in this class. |

Rules: no "Oops", no "Whoops", no "Something went wrong" alone. Name the thing that failed and the next action. No em-dash. No exclamation marks in error copy.

## 7. Accessibility

Target WCAG 2.2 AA, with three that the classroom context raises above the usual:

1. **Projector contrast.** Everything on the room screen meets 7:1. `--ink` on `--paper` is 16.1:1, so this is a property of the palette rather than a per-screen audit.
2. **Distance legibility.** Roster names are 17px weight 500, the counter is 48px. The ring is 20px with a 1.5px stroke, which holds at four metres.
3. **One-handed use.** All primary actions sit in the lower 40 percent of the phone viewport, and every target is at least 44px.

Plus the baseline: visible focus at 3:1 on both sides, semantic landmarks, a skip link, labelled controls, no keyboard trap in sheets, focus returned to the invoking element on close, `aria-live="polite"` on the counter only (never on the roster, which would read every scan aloud).

**State is never colour.** This is an accessibility requirement before it is a taste one: presence is a ring and a check, absence is a ring and a word, error is text plus a red border, limit is words. A monochrome rendering of the room screen loses nothing.

**Reduced motion is a gentler equivalent, not silence.** The check still appears, it just cross-fades instead of drawing. The QR progress bar becomes `New code in 0:42`. Sheets appear without travelling. The scan landing keeps its counter tick because that is information, not decoration.

A specific one for the QR: the code is an image with an accessible name stating its purpose and remaining validity, and the short-code fallback is always reachable by keyboard.

## 8. Empty, loading, error: the four-state rule

Every list and panel designs four states before it ships.

| Surface | Loading | Empty | Error | Full |
|---|---|---|---|---|
| Courses | 6 skeleton rows, same height | Instructional, one quiet link | Named failure, retry | Rows, search, no pagination |
| Roster | 8 skeleton rows + QR skeleton frame | `No students enrolled` | `Roster could not load` + retry, QR keeps rotating | Rows, counter, actions |
| Ledger | 5 skeleton rows | `No points yet this month` | Named failure, retry | Rows, month control |
| Redemption queue | 5 skeleton rows | `Nothing waiting to be delivered` | Named failure, retry | Rows, bulk bar on selection |
| Rewards | 6 skeleton cards, 3:2 ratio | `No rewards are live right now` | Named failure, retry | Grid |

A screen that has not designed its empty and error state is not finished.

## 9. What we deliberately do not do

- We do not let staff edit a check-in silently. A manual check-in always carries a note and the staff member's name, and the row shows both.
- We do not show a countdown louder than the code. The QR is the object, the timer is support.
- We do not auto-close the room. A room ends when the teacher closes it or the session ends, and the screen says which.
- We do not chase a session that another human has taken. Read-only plus a sign-in prompt.
- We do not put the student's LINE flow behind a login of ours. LINE owns that identity.
- We do not ask the user to configure the interface before using it. No view modes, no density, no layout picker.
- We do not add a third tap to reach the room. The sessions screen is a disclosure, not a step.

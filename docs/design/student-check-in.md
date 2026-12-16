# 1. Verdict

The screenshot leaves a checked-in student wondering whether to scan again. The bright header Scan and oversized balance outrank the receipt, while the live ring describes the class even after the student has attended. [SessionCard] already offers a class-specific scan before attendance, but [Home] puts it below the pass and the legend. Lead with the student's status for this meeting, give the next action the only solid red button, and turn that space into a receipt when attendance is recorded.

## 2. Tap-affordance audit table

Reference: S__20496392.jpg, showing a scrolled, signed-in view. Sizes below are CSS targets from [theme] and [student styles] at a 16px root. The screenshot alone cannot establish hit areas.

| Element | Current appearance | Tappable? (perceived vs. actual) | Problem | Recommended fix |
|---|---|---|---|---|
| Header Scan | High-contrast QR pill, 44px minimum height | Yes / yes, [PocketTopBar] opens an unscoped scanner | “Scan” omits the goal. Beside Sign out, it remains the strongest action after success. Error prevention suffers because this route omits the expected session. | Lead with the existing scoped “Scan to check in” inside the active meeting. Keep a quiet “Scan a class QR” fallback below the list when no scoped Scan is visible, and on other tabs. |
| Sign out | Plain grey text between identity and Scan | Easy to miss / yes, [PocketTopBar] | A session-ending action sits beside the urgent action. | Keep identity and a clearly separated, underlined Sign out in the header. |
| Pass / View rewards | Red artwork, 40–54px balance, divider and chevron | Whole pass looks interactive / only bottom link, 44px minimum, [Home] | Decorative emphasis pulls attention above the task. The chevron correctly signals navigation but the link boundary is unclear. | Keep the original points card above Your classes. Make the whole pass a rewards link with the existing chevron. |
| QA verification heading | Bold title and muted summary, no arrow | Looks static / [CourseRow][Home] links to course details | The actual destination lacks a signifier. | Add “Class details ›” to the linked summary, with Pin outside it. |
| Session card and Live | Rounded outlined panel with a red dot pill | Looks like a tile / container and badge are static, [SessionCard] | More button-like than the course link. Live answers whether class is running, not whether I attended. | Static grouped content without pressed styling. Lead with “Checked in” or “Check-in open”. Use “Class live” as secondary text. |
| In-card Scan | Full-width primary button when live and unchecked, absent from the screenshot | Yes / yes, [SessionCard] passes session ID | Good mapping, but it competes with header Scan and can sit below pinned courses. | Keep this action inside the matching course below the wallet. Avoid a second copy on Home. |
| Ringed 1 | Small outlined circle, 20–26px across | Resembles a selector / taps follow the parent course link, no session selection | [AttendanceDots][Home] is aria-hidden. A legend demands recall and the ring persists on success. | Remove dots and key from Home. Show “Class 1 of 1 · Checked in” once. Use numbered rows with written outcomes in details. |
| Checked in | Full-width inset surface, red tick, former button position | Looks pressable / static div, [SessionCard] | False affordance weakens visibility of the final result. | Unboxed check icon and heading, then actual earned points. No press effect, focus stop or chevron. |
| Pin | Small tilted pin and label, 44×44px | Yes, weakly / yes, [CourseList][Home] | Scope and reordering are unclear. Saved per student in this browser. | Separate outlined Pin / Unpin toggle. Announce “Pinned to top of Your classes” and keep the temporary-storage warning. |
| Classes / Rewards / Bag | Icon, text and selected capsule, 56px minimum height | Yes / yes, [router][PocketTopBar] and [ScanTabBar][CheckIn] | Clear navigation. In the scan workspace Classes can return to an unfinished confirmation. | Retain labels and selection. Preserve “Check-in pending · Return to Classes to confirm” while browsing before confirmation. |

## 3. Check-in state matrix table

Read three independent fields in order. **Schedule** comes from session status and optional start time. **Availability** comes from [Session.IsOpen][domain] (live), then QR validity, student identity and eligibility. **Outcome** comes from checked_in or a confirmed response for this student and session. After verifying the selected class and identity, a recorded receipt wins over a stale code or closure, as in [CheckInScreen][CheckIn]. A QR expiring does not close the class.

| State | Entry trigger/timing | Student’s primary question & goal | Primary CTA | Secondary information | Feedback/confirmation | Points treatment |
|---|---|---|---|---|---|---|
| A · Upcoming | Scheduled, future or undated, unchecked | When is it? | None | Class, date and time if supplied | “Check-in hasn’t opened” | Balance only |
| B · Next | Earliest known future start, still scheduled | Should I scan yet? | None | “Next” and start time | “Wait for your teacher to open check-in” | No promised award |
| C · Start passed | Still scheduled at or after start, unchecked | Did I miss it? | None | Scheduled time | “Check-in isn’t open. Ask your teacher.” | No award inference |
| D · Just opened / live | Server reports live, unchecked | How do I attend? | Scan to check in | Course, meeting, time | “Check-in open” | “Up to N points” only with known maximum |
| E · Scanning / validating | Tap Scan or open QR link | Has it worked? | Aim camera, then wait | Cancel while scanning | “Checking code…” | No change |
| F · Identify / review | Valid QR, identity needed or resolved | Is this my name and class? | Continue, then Confirm check-in | Student number, course, Change student | Display eligibility before posting | Eligible amount, zero or unknown |
| G · Submitting | Confirmation sent | Is it saving? | None | Keep meeting visible | “Checking in…” | Wait for response |
| H · Recorded | Positive receipt, live or closed | Am I done? | None required | Checkmark, course, session | “Checked in” | Actual award or explicit zero |
| I · Repeat | Same student and session already recorded | Did I scan twice? | None required | Existing receipt | “Already checked in. No need to scan again.” | Prior class total once |
| J · Invalid / different QR | Invalid, expired, exhausted or mismatched code | Which code do I need? | Scan new QR when available | Selected class and specific error | No confirmation | Unchanged |
| K · Blocked / uncertain | Identity, enrolment, camera or request failure | What can I fix? | Cause-specific recovery | Keep class context | Never imply success or absence on timeout | No optimistic credit |
| L · Closed, unchecked | Closed and verified no attendance | Can I still check in? | None required | Class details | “Check-in ended · No check-in recorded” | No new scan award |
| M · Cancelled | Cancelled in detail | Should I attend? | None | Meeting name | “Cancelled” | No projected award |
| N · Multiple meetings | More than one relevant session | Which class needs me now? | Scan selected live class | Now, Next, Later, Completed | Each outcome stays with its session | Per-session receipts, one balance |

[Student.homeCourses and sessionHeld][service] count live, closed and elapsed scheduled meetings as held. The summary labels live first, even if checked in, and labels held unchecked non-live meetings missed. Cancelled meetings are omitted from dots. These are reporting rules. C and L deliberately use different student copy. [Course detail][detail] already distinguishes elapsed scheduled from closed.

## 4. Redesigned screen, state by state

[Open the interactive design preview](student-check-in.html). Its sample data and simulated QR illustrate the proposal. The following specifies production behaviour.

**Home layout.** Keep the dark theme. Use 20px side margins, a compact identity header, then the original points card, Your classes and the existing bottom tabs. Keep the current meeting under its course heading at the top of Your classes, outside search and pin sorting. The pass stays in place across Home states. Only its balance updates after an award. Place its 52px full-width action immediately below the meeting details, visible without scrolling at 375×667 and default text size. Use one shared [SessionCard] presentation on Home and course detail. Move the detail page’s progress block below live meetings. Use ordinary text for outcomes throughout.

**A — Upcoming.** Under Later, show the course, meeting name and start on one wrapping row, followed by “Check-in hasn’t opened”. Put undated rows under “Time to be confirmed”. No grey disabled button or Live badge.

**B — Next.** Promote the nearest dated future meeting when nothing is open. Show “Next · 16:49” and the waiting instruction. Start time is not an opening promise. [Home data] polls every 20 seconds while wanted and enables focus refetch. Switch to D on fresh live data, without auto-opening the camera. Keep the fallback scanner available during refresh lag or an empty list.

**C — Elapsed but scheduled.** Keep “Scheduled for 16:49” with the neutral instruction in the matrix. Do not derive closure from the device clock or a summary cross. Re-evaluate on refresh, including reopening.

**D — Open.** Under QA verification show “Now · Check-in open”, “Class Attendance 1 · 16:49”, then the QR button. Put the potential points line below it. Carry the session ID through scan and rescan. Replace the empty-list instruction “tap Scan above” with an adjacent “Scan a class QR” action.

**E — Camera.** Open [QrScanner] immediately with “Scan your teacher’s QR” and Close. On decode, dismiss the camera, announce validation and ignore additional frames. Close returns focus to the initiating control. Direct QR entry starts at validation. Reading a code alone never shows a receipt.

**F — Review.** Follow [CheckIn]. When needed, collect the six digits after W, then Continue. Otherwise show the resolved name and number directly above the class. Offer Change student. Show “Eligible for N points”, “Attendance only · 0 new points” or “Points depend on class limits” according to scan data. A zero preview alone must not block attendance. Show Confirm check-in only when allowed.

**G — Processing.** On tap, immediately disable repeat confirmation and student switching. Announce “Checking in…” in place. Keep the receipt offscreen until the result is known. [CheckIn.forScan][transaction] commits attendance with the award, permits attendance without an award and rolls back on hard failure.

**H — Success.** On confirmation, replace the action immediately with a persistent, politely announced receipt. For the screenshot, keep the points card and Your classes above **“QA verification”**, then show **“✓ Checked in”**, “Class Attendance 1 · 16:49 · Class live”, “10 points earned”. No ring, duplicate count or red Scan. Show “No new points for this check-in” for a confirmed zero. Use “View class details for points” when the Home summary lacks the amount. Keep balance separate from earned points. If rewards fail, retain attendance and retry rewards only. Keep Back to classes for full login and Back to start for scan-only entry.

**I — Repeat.** Skip confirmation on known attendance. Reuse H with “Already checked in” and “10 points for this class” if verified. No count-up or second balance increment. Preserve a resolved receipt even if the QR has since rotated. Never transfer it to a different student or meeting.

**J — Code recovery.** Follow [student errors]. Expired: “This code expired. Scan the latest QR.” Invalid: “Scan the Warwick QR on your teacher’s screen.” Exhausted: “Ask your teacher for a new code.” Mismatch: “This code is for [course, meeting]. Scan the code for [selected meeting].” Keep the selected session on retry. Never offer confirmation for a mismatch.

**K — Other failures.** Camera denied: “Allow camera access in your browser, then try again” with Retry and Close. Wrong identity or enrolment: Change student or ask the teacher. Expired account: contact the office. On lost response show “We couldn’t confirm attendance” and offer “Check status” to re-read the record before another submission. If still unknown, keep that message. A failed read is never a missed class.

**L — Closed.** In history use “No check-in recorded” and “Ask your teacher if this looks wrong”. On SESSION_CLOSED replace the current rescan emphasis with a return link. Verify absence before claiming it. If a new live response arrives, show D or H according to attendance.

**M — Cancelled.** Keep the dated row in course history with “Cancelled”. Exclude from Next and missed counts. Preserve existing recorded attendance separately if supplied.

**N — Several classes.** Place unchecked live meetings first. If two are open, offer “Choose your class” with labelled course, meeting and time rows. Selecting one reveals its scoped Scan and “Change class”. Sort future dated meetings by start, first Next then Later. Show completed receipts compactly below, keeping a just-confirmed receipt visible on return. Keep pin order within Your classes. [MyClasses][store] returns at most 200 live/scheduled rows. Use course detail for closed history until a complete daily feed exists. Never infer “All done today” from partial data.

**Accessibility.** Use at least 44×44 CSS px per control with 8px separation, visible keyboard focus, text plus icons and no colour-only states. Require 4.5:1 for normal text, 3:1 for large text, meaningful icons and focus indicators. Use white on #C8102E for the primary action. Allow wrapping at 200% zoom, reserve bottom safe-area space and respect reduced motion. Announce progress and success once via status, actionable errors via alert. Keep static receipts out of the tab order.

## 5. Prioritised change list

| Priority | Type | Change and impact | Effort |
|---|---|---|---|
| P0 | UI-only | [SessionCard] puts attendance first, removes the inset pseudo-button and demotes Live. Stops the repeat-scan cue. | Small |
| P0 | Flow change | [Home] keeps scoped scan inside Your classes below the pass, removes duplicate Home actions and keeps [PocketTopBar] fallback reachable. Prevents wrong-class scans. | Medium |
| P0 | Flow change | [CheckIn] preserves receipt precedence, suppresses closed-class retries and reconciles uncertain writes. Prevents misleading failure and credit. | Medium |
| P0 | Needs product decision | Decide when an elapsed scheduled class may be called missed. Use C meanwhile. | Small decision, reporting changes separate |
| P1 | UI-only | Full-card rewards link, explicit details link, labelled history and Pin feedback. Removes legend and clarifies navigation. | Small |
| P1 | Flow change | Add simultaneous-class selection and chronological grouping outside filters. | Medium |
| P2 | Needs product decision | Decide whether complete daily history on Home warrants additional data. | Large if required |

## 6. Open questions

- Does the school want a separate advance-opening signal or closing deadline? The inspected student contract exposes live status and QR expiry independently. No countdown is justified.
- Should reporting mark a scheduled meeting missed at its start if it never went live? Who can correct that record, and what should the student be told?
- Which timezone defines Today across devices, and should undated or truncated schedules appear in a complete daily view?
- Can students expect later manual credit after attendance-only success? The transaction supports zero immediate points. No later award or timing is promised here.

## 7. Acceptance criteria

1. **First visit.** The points card precedes Your classes before and after check-in. With one unchecked live meeting at 375×667, its name and Scan to check in appear above the fold. The selected QR carries its session ID. A scan-only visitor without identity enters the six digits and reviews the class before confirmation. Neither path records attendance on decode.
2. **Success.** Double-tap Confirm on a slow connection. One submission runs. On a 10-point award, the receipt announces once and Home shows Checked in while still live. With zero points it still confirms attendance. A reward fetch error leaves the receipt intact.
3. **Second scan.** Rescan the same meeting as the same student. Show the prior receipt with unchanged balance, no award animation and no confirmation button. A mismatched QR instead names the other class and preserves the expected session on retry.
4. **Missed opportunity.** Advance past the scheduled start without a status change. No false closure appears. Close without attendance and verify L in details. Close with attendance and verify H. Reopen and re-evaluate from server data.
5. **Multiple meetings.** Pin a future course and filter out the live one. Now remains reachable. With two live meetings select the second, check in and verify only that receipt changes. Next stays chronological and the first class remains actionable.
6. **Recovery.** Deny camera access, close and verify focus returns. Expire a QR while live and rescan. Drop the response after a committed confirmation and recover the receipt by reading status without another award.
7. **Access.** At 200% zoom and with reduced motion, long names wrap, tabs obscure no action, and keyboard and screen-reader users can identify attendance, navigate to details and toggle Pin without relying on a legend.

[Home]: ../../web/src/routes/student-home.tsx
[SessionCard]: ../../web/src/shared/session-card.tsx
[PocketTopBar]: ../../web/src/app/router.tsx
[CheckIn]: ../../web/src/routes/checkin.tsx
[detail]: ../../web/src/routes/student-course.tsx
[theme]: ../../web/src/styles/theme.css
[student styles]: ../../web/src/styles/student.css
[Home data]: ../../web/src/shared/student-data.tsx
[QrScanner]: ../../web/src/shared/ui/qr-scanner.tsx
[student errors]: ../../web/src/shared/student-copy.ts
[domain]: ../../internal/domain/entities.go
[transaction]: ../../internal/service/attendance_checkin.go
[service]: ../../internal/service/student.go
[store]: ../../internal/store/attendance.go

# 04 Designer Decisions

The gaps the source documents expose, the design answer to each, then scope, metrics, QA and handoff. Direction: [00-taste-direction.md](00-taste-direction.md).

## 1. Gap to decision

### 1.1 `/admin/Home` is branding only

The admin landing page has no metrics and no shortcuts, yet it is the default route. Staff therefore learn to ignore the first screen, and the product's real entry point becomes a menu.

**Decision.** The local product's home is `Courses`, not a dashboard. A dashboard of attendance percentages would be a metric nobody acts on at 8:55am. The one thing worth surfacing on arrival is the course the user last opened, as a single `Continue` row above search. That is a resume affordance, not a dashboard. Two destinations total: `Courses` and `Rewards`. Anything else is a detail of one of those.

### 1.2 The student check-in URL is 404

`/Student/Checkin?attendanceId=...` does not exist on the live site; check-in lives inside the LINE web client at `/web/course-detail/:id` behind OAuth.

**Decision.** We own the student surface now, at `/checkin/:token`. The token in the QR is the whole URL, so a scan opens our page directly with no login, no LINE, no OAuth round trip. The room screen shows the instruction in one line under the QR, in Thai and English, because the teacher will be asked "how do I do it" twenty times. LINE stays available as an optional sign-in later; it is not a requirement to check in.

### 1.3 No manual check-in toggle

Warwick produces check-in state only from student QR scans, and offers no admin correction.

**Decision.** We are the record now, so we offer the correction Warwick lacks: `Add check-in` in the absence view, with a required note and the staff member recorded on the row. The row then shows `Added by Waranya, 09:21` rather than pretending the student scanned. The distinction survives in the data (`source = manual`) and in the ledger view, which is what makes the capability honest rather than a lie.

### 1.4 The QR self-closes after five rotations

Warwick's modal closes after five refreshes, leaving no persistent code. The local project's reason to exist is the always-on room.

**Decision.** The room is persistent by design, but it is not immortal. It has three honest end states: `paused` (teacher closed the tab), `cycle_exhausted` (the server stopped issuing), and `session_ended`. Each is a full-panel state with one action. The QR is never a silent blank rectangle. This is the single most important design decision in the product.

### 1.5 Three distinct point paths

Campaign-driven awards, per-session `AddParticipationPoint`, and manual adjustments all move points, and they read as three unrelated features.

**Decision.** One ledger, three origins, and the origin is a visible column in every ledger row (`Campaign`, `Class`, `Adjustment`). The product never offers a fourth path. When a teacher awards in the room, the sheet says which origin it is writing: `Class participation` in its subtitle. That single word prevents the "why did this student get points twice" support ticket.

### 1.6 Dual identity: GUID and W-number

Every lookup crosses between an internal GUID and a public `W######`, and the check-in DTO carries the GUID while every human-readable surface carries the W-number.

**Decision.** The W-code is the identity shown to humans, always in mono, always adjacent to the name, never truncated. The GUID never appears in the UI. Search matches W-code, English name, Thai name and nickname in one field, and the result row always shows the W-code so a mistyped name cannot select the wrong student. Awarding points to the wrong student is the worst recoverable error in the product.

### 1.7 Campaign-as-session-key

`AddParticipationPoint` takes `attendanceID` = the attendance campaign id and `courseID` = the course id, not the session row id.

**Decision.** Invisible to the user, dangerous to the implementer. The design encodes it in one place: a single `awardPoints` command that takes the session object and derives both ids internally, with the pairing asserted in a test. No component ever passes an `attendanceID` directly.

### 1.8 Shared campaign templates and the `Limit` rule

Attendance campaigns are shared across courses, and correctness depends on `Limit` per class. The campaign list does not expose per-course instances.

**Decision.** Never show a campaign as a global object in this product. Campaigns appear only as properties of a session: `10 points per student, max once` on the session row, and `Max 10 per class` in the award sheet. The user's mental model is per-class, because that is the only true model.

### 1.9 No check-in timestamp in the roster

Warwick's roster exposes a boolean and points, no time.

**Decision.** We store `checked_in_at`, so the time is real and we show it where it earns its place: in the absence view and the CSV, as `09:14` in the row's trailing metadata. It stays out of the room screen, because mid-class the teacher needs state, not history. The old rule was "do not invent a time"; the new rule is "only show a time we actually have".

### 1.10 Single staff session, `ErrAuthConflict`

Warwick allows one active staff session per account, and a human login invalidates pooled sessions.

**Decision.** Not our constraint any more. Multiple staff sessions per account are allowed, because a teacher on a classroom desktop and a coordinator on a laptop may share a login and neither should be ejected mid-class. What we keep from the old design is the read-only degradation: when a session expires mid-class, the roster stays visible and the banner offers `Sign in again` rather than replacing the screen with an error.

### 1.11 Publication is a separate server-side filter

Admin shows 205 courses and 44 rewards; the web client shows 36 and 40.

**Decision.** Two audiences, two counts, and the UI says which. Staff surfaces count what the admin can manage. Student surfaces count what is published. No shared "total" number, because the number would be wrong for one of the two readers.

### 1.12 Light only, for now

**Decision.** No dark mode in this plan. The two dominant contexts are a lit classroom projector and LINE's white webview. `data-theme` is reserved in the tokens so it can be added without a rewrite, and the grays invert cleanly when it is.

## 2. The Apple pass: what the direction changed

The first draft of this plan was a good system with too many knobs. The revision took things out. Recording the removals here, because a design doc that only lists what was added is a doc that hides its decisions.

| Removed | Was | Now |
|---|---|---|
| Density switch | Three modes the operator had to set before the tool worked | One design, set at projection scale, calmer at a desk, single column on a phone |
| Amber and green | Status hues for absence and success | Two hues total: one blue for interactive, one red for stop. Presence is a ring and a check |
| Row rail | A 3px amber bar on unmarked rows | A 20px ring at the leading edge, the same vocabulary as Reminders |
| Hairlines everywhere | A 1px line under every row | Space groups rows, a hairline only where a group ends |
| Plex webfonts | 180 KB, four families, self-hosted | The system stack. Zero bytes. Thai falls to the OS Thai face |
| Timed transitions | `120 / 200 / 240ms` curves | Springs, damping 1.0 default, interruptible, feedback on pointer-down |
| Third nav destination | Absence report as a top-level item | It belongs to a session; reachable from the room's overflow |
| Sessions as a step | Courses -> Sessions -> Room | Courses -> Room. The class list is a disclosure on the row |

What was kept, because it was right the first time: the QR as the one loud object, honest end states for a dead code, the ring-and-check idea in spirit, the four-state rule, the failure matrix, and every data-model trap in section 1.

## 3. Scope

### In

1. Tokens and primitives: button, field, combobox, presence mark, status, table, sheet, dialog, toast, empty, error, skeleton, counter chip, connection status.
2. Courses list with resume row, search, and a class-list disclosure.
3. Room screen: persistent QR with honest end states, short-code fallback, live counter, roster with the scan landing, award sheet with limit and undo.
4. Absence view inside a session, with local annotation and export.
5. Points ledger per student.
6. Rewards list and redemption queue with bulk deliver, reject-with-reason, partial-failure handling.
7. Bilingual string layer, English primary on staff, Thai primary on student.
8. Three breakpoints, one design.

### Out

1. Any write Warwick does not expose: no manual check-in, no ledger delete, no fabricated timestamps.
2. A dashboard of aggregate metrics.
3. Dark mode.
4. A view-mode, density or layout switch.
5. Charts and trend lines. Nothing in the data model supports a defensible trend at this scale.
6. Course, campaign or student creation. That stays in the Warwick admin, which already does it with Excel import.
7. Push notifications to students. LINE owns that channel.
8. The student's own login flow. LINE identity is not ours to redesign.

## 4. How we know it worked

| Signal | Target | Why this one |
|---|---|---|
| Time from `Courses` to QR on screen | under 6 seconds, p90 | The teacher's real constraint, now two taps |
| Scans that fail because the code expired | under 2 percent | The rotation design's whole job |
| Points awarded to the wrong student | zero | The worst recoverable error |
| Sessions left `cycle_exhausted` with students present | under 1 percent | The honest-end-state design |
| Redemptions delivered older than 3 days | under 5 percent of the queue | The age-in-row decision |
| Staff support messages about "where is the code" | falling week over week | The persistent room's purpose |

Not measured: page views, session length, feature adoption. An operations tool is judged on whether the queue is empty.

## 5. QA checklist before calling any screen done

**Craft**
- [ ] No colour outside `tokens.css`; no hard-coded hex in a component.
- [ ] Exactly two hues on screen: blue for something pressable or live, red for something stopping. Nothing else.
- [ ] No colour encodes state. Remove every hue from a screenshot and the screen still reads.
- [ ] One radius scale, and the QR image is the only 0-radius object.
- [ ] No em-dash, en-dash, emoji, uppercase Thai, italic Thai.
- [ ] Every number in mono with tabular figures; signed values carry the sign.
- [ ] Tracking is size-specific, not one value across the scale.
- [ ] Labels above inputs; no placeholder-as-label; errors below the field.

**Apple-specific**
- [ ] No webfont loaded. `document.fonts` shows nothing of ours.
- [ ] Button feedback lands on pointer-down, not release.
- [ ] Nothing has a fixed animation duration; motion is a spring or the documented `--ease-spring` stand-in.
- [ ] A sheet can be grabbed mid-flight and follows the finger from its live position.
- [ ] Chrome is a material with content scrolling under it, and there is no 1px border under the top bar.
- [ ] No light material stacked on another light material.
- [ ] One design at three breakpoints. There is no mode switch anywhere.

**Contrast and distance**
- [ ] Body 4.5:1, roster names and headings 7:1, focus ring 3:1 on both sides.
- [ ] Room screen readable at 3 to 5 metres: 17px names at weight 500, 48px counter, 20px ring.
- [ ] Every target 44px on a phone; primary action in the lower 40 percent.

**States**
- [ ] Loading, empty, error and full designed for every list and panel.
- [ ] The QR has four states and none of them is a blank frame.
- [ ] Optimistic actions have an undo or an inline revert.
- [ ] Bulk actions report partial failure and keep the failed selection.

**Behaviour**
- [ ] The roster never reorders on a live update.
- [ ] The counter is `aria-live="polite"`; the roster is not.
- [ ] Focus returns to the invoking element when a sheet closes.
- [ ] Reduced motion: the check cross-fades, the QR progress becomes text, sheets appear without travelling.
- [ ] `prefers-reduced-transparency` and `prefers-contrast: more` both resolve to a solid, legible surface.
- [ ] Offline is a persistent banner with a queue count, never a toast.

**Copy**
- [ ] Every error names what failed and what to do next.
- [ ] No "Something went wrong", "Oops", "Whoops".
- [ ] Both languages present on every staff string; Thai reviewed by a speaker.
- [ ] No Warwick stack trace ever rendered to a user.

## 6. Handoff order

Build in this order; each step is usable on its own.

1. **Tokens and base.** Drop in `tokens.css`, confirm the system stack renders Thai acceptably on the school's actual laptops, set the two breakpoints. Nothing looks designed yet and everything is already consistent.
2. **Primitives.** Button with press feedback, field, presence mark, status, table, sheet with a real spring, empty, error, skeleton. Build them against the room and redemption screens' real needs, not in the abstract.
3. **Courses and the disclosure.** The two-tap path to the room. Read-only until phase 2 lands the write path.
4. **Room screen.** QR panel with all four states, then counter, then roster with the scan landing, then the award sheet. This is 60 percent of the product's value.
5. **Absence view.** Small, inside a session, and the surface Warwick lacks entirely.
6. **Ledger and redemption queue.** The desk surfaces. Bulk with partial-failure handling.
7. **Bilingual pass.** Every string, both languages, reviewed once at the end with a speaker.
8. **Motion and accessibility pass.** Reduced motion, reduced transparency, increased contrast, keyboard only, and the whole product at a phone width.

## 7. Open questions for the product owner

These need an answer before step 4, not before step 1.

1. **Does this system own the data, or does Warwick?** The architecture docs assume we own it, since we are building a Postgres database and a Go service. If Warwick stays authoritative, sections 1.2, 1.3, 1.9 and 1.10 above revert to their original answers.
2. Does the QR carry a short code as well as the URL? The typing fallback depends on it, and if there is none the panel must say so honestly.
3. What is the QR TTL, and is it short enough to be worth a progress line? Anything under 30 seconds wants a visible countdown; a minute or more does not.
4. Do the school's Windows laptops render Thai acceptably with Leelawadee UI? If not, one webfont is the documented exception and it is only Noto Sans Thai.
5. Who owns Thai copy review, and can they commit to a review before release?
6. For redemptions, is `Delivered` set by the person who hands over the item, or by a separate fulfilment desk? This decides whether the queue needs an assignee.

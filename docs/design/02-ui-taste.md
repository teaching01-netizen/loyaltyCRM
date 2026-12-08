# 02 UI Taste

Screen recipes. What good looks like surface by surface, plus the banned list. Tokens and type come from `01-design-system.md`.

## 0. The two rules that decide every screen

**The exception is loud, the normal is quiet, and neither uses colour.** A roster is not a list of successes, it is a list of people you still need. Unmarked students hold `--ink` at weight 500. Checked-in students drop to `--muted`. That is the entire mechanism. No rail, no green, no amber, no badge.

**One object is allowed to be loud.** On the room screen it is the QR. On the rewards surface it is the reward image. Everywhere else the loudest thing is a single primary button.

## 1. Shell

```
+---------------------------------------------------------------+
| Check-in          Courses   Rewards            [search]  [live]|  material bar, content scrolls under
+---------------------------------------------------------------+
|                                                               |
|  page content, max 1120px, 24px gutters, scroll-edge fade top  |
|                                                               |
+---------------------------------------------------------------+
```

- **Two destinations, plus search.** The earlier plan had three; the absence report moved inside a session where it belongs. Navigation depth is a symptom of unclear structure.
- The bar is a material: `rgba(251,251,253,.72)`, `saturate(180%) blur(20px)`, a 1px white top edge, and content scrolling underneath. No bottom border. Where content meets it there is a scroll-edge gradient.
- Active route is `--blue` text with no fill and no pill. Apple's tab bars mark the current place with colour and weight, not a background block. Weight 500 plus blue is enough.
- Search is an icon that expands in place to a field, not a separate screen. It finds courses, students and rewards together.
- Connection status is a dot plus a word. Offline adds a persistent material banner under the bar with the queue count: `Offline. 3 check-ins waiting to send.` A toast is wrong here; it disappears and the operator is left guessing.
- The bar height is 52px, not 72. A chrome bar that eats 15 percent of a projector is a chrome bar that was designed on a laptop.

## 2. Courses list

The desk surface a coordinator uses to find a course and hand it to a teacher.

- Page header: title, one line of context (`53 courses in attendance this cycle`), and nothing else. No stat cards above the list.
- **The course row opens the live session directly.** The old path was Courses -> Sessions -> Room, three taps and one screen that existed only to be passed through. Now the row's primary action is `Open room`, and it goes to the current or next session. A chevron on the row reveals the full class list when someone actually wants it. That disclosure is the sessions screen, demoted to where it belongs.
- Row anatomy: course name in `--text-md` weight 500, cycle as `8 Aug - 3 Oct 2026` in `--text-sub` `--muted`, enrolment count right-aligned mono, and a quiet `Open room` on the trailing edge. It is always visible, not hover-only, because half the users are on a tablet.
- Cycle state is a word: `In cycle`, `Ended 12 Nov`, `Starts 5 Jan`. `--text-sub`, `--muted`. No pill, no dot, no colour.
- Row height 52. Hover fills `rgba(0,0,0,.03)`. No shadow, no lift, no scale. Rows are separated by space, with a hairline only where a group ends (for example between "This week" and the rest).
- 53 rows do not paginate. Pagination at this scale is a delay for no reason. If the list passes 200, add a sticky filter row, not pages.
- Empty state is instructional: `No courses in attendance. Courses appear here once a coordinator adds an attendance campaign.` Plus a quiet link to the admin console.

## 3. Sessions (a disclosure, not a screen)

When the chevron is opened, the class list appears inline under the course row. Not a route change, not a page. This is the one place a disclosure is right: the information is a detail of the course, not a destination.

- Each class is a row: `Class Attendance 3`, the roster count, and a state word (`Not started`, `Live`, `Closed 12 Aug`, `3 awards`). If the API does not expose a date, the row shows the sequence and nothing invented.
- The `Live` row is the only place a status dot appears in this list, and it does not pulse. A pulse is decoration pretending to be information.
- Trailing action: `Open room`.

## 4. Room screen (the product)

The screen a teacher projects. This is where the taste decisions actually matter.

```
+-------------------------------------------------------------------+
| ACT Science PPP            Class Attendance 3        Live   Close |
+---------------------------------+---------------------------------+
|                                 |  11 / 18                        |
|      [ QR, 0 radius ]           |  not yet in                     |
|                                 |                                 |
|      New code in 0:42           |  ( ) Payton R.   W240567   +    |
|      Show code for typing       |  (*) Adisak S.   W123456        |
|                                 |  ( ) Napat K.    W241190   +    |
+---------------------------------+---------------------------------+
```

- Two columns, 5:4, QR left. Under 900px it stacks: counter, QR, roster.
- The QR sits in a `--radius-xl` frame with a white fill, 32px padding and a hairline. The image inside is 0 radius, pure black on pure white, at least 480px at desktop. It is never tinted, never blurred, never covered, never animated.
- Rotation: a 2px `--blue` progress line under the code drains over the TTL the server returned. At expiry the code is replaced, not blanked, and the line restarts. No countdown numerals above 60 seconds; below 60 the seconds appear as mono text.
- The rotation stop after five cycles that Warwick enforces is a real problem in a room. The panel handles it honestly: at the end it does not go blank. It shows `This code has finished its cycle` with a single primary `Start a new code`. The room stays open.
- `Show code for typing` reveals the short code as large mono text, for the student whose camera will not focus. Same TTL, same rotation. This is the accessibility path and it exists from day one.
- **The counter is the only `--text-display` in the product**: `11 / 18`, mono, tabular, with the words `not yet in` beneath it at `--text-sub`. It ticks with the UI spring on each scan and does not animate otherwise. No confetti, no sound, no toast per scan.
- **PresenceMark does the work.** A 20px circle at the leading edge of every row: a 1.5px `--ink` ring when the student has not arrived, a filled `--ink` circle with a white check when they have. It is display only and must not look tappable, so it has no hover state and no cursor change. This is the same vocabulary as Reminders and Mail, and it survives a projector, a monochrome screenshot and colour blindness.
- Roster rows: name in `--ink` weight 500 for the not-yet-in, `--muted` regular for the checked-in. W-code in mono `--muted`. State word. Points. A `+` action only where the server says `StudentGivePoint` is true. Rows do not reorder on check-in; reordering under a reader's eye is the worst thing a live list can do. The row settles in place and stays.
- **The scan landing is the product's one moment of delight.** The ring fills, the check draws itself over 240ms with a slight settle, the counter ticks, and the row's name fades from ink to muted. No toast, no banner. A teacher who has done it forty times still feels it, which is exactly the point.
- The points action opens a sheet, not a browser prompt: student name, current balance, a stepper starting at the campaign's point value, the per-class limit in words (`Max 10 per class`), and `Award 10 points`. The sheet springs in from the bottom, can be grabbed and dragged down to dismiss, and is optimistic with a 4 second undo, because the server round trip in a classroom is slower than the teacher.
- Absence is not shown in the room. The teacher is managing presence; the absence view is a desk surface reachable from the room's overflow menu.

## 5. Absence view (inside a session, not in the nav)

- Reachable from the room header's overflow (`View absences`), not from the navigation. It belongs to a session.
- StatStrip on top: `4 not in`, `11 in`, `3 awards given`, `82% attendance`. Space between the figures, hairline only at the group's outer edge, no cards, numbers in mono.
- Then a list of the students who did not check in, same row anatomy, and one action: `Add check-in` which opens a small sheet asking for a note. It writes a real check-in with `source = manual`, and the row afterwards shows `Added by Waranya, 09:21` so the record says a human put it there. This is the correction Warwick never offered, and the label is what keeps it honest.
- Export is a single quiet action. No filter panel until someone asks for one.

## 6. Points ledger

- A student's ledger reads as an append-only story. Award rows are neutral. Spend rows are neutral with a minus. Correction pairs are visually linked: the original row and its `Adjusted` counterpart share a 2px `--line` left rail and the correction carries a `Correction` label. This is the one place a rail is right, because it expresses a relationship between two rows rather than a status.
- Points column right-aligned mono, signed, negative in `--red`. Nothing else in the row is coloured.
- Descriptions come from Warwick as sentences (`Congratulations! You got 50 points from ...`). Do not restyle them into chips. Render them in `--text-base`, truncate at two lines, full text on expansion.
- A month selector is a segmented control of six months, not a dropdown. The API already offers exactly six.

## 7. Rewards and redemption (staff)

- Rewards list: image at 3:2, 96px wide, `--radius-md`, never a placeholder box. Name, point cost in mono, validity window, `21 redeemed` in `--muted`. Out-of-window rewards are not hidden; they are shown with `Ended 31 Dec 2022` and their actions removed.
- Redemption queue is the operational screen. Sort by age, oldest first, and show age in the row (`2 days`) rather than in a tooltip. `Redeemed` rows are the queue; `Delivered` and `Rejected` are a filter, not a tab bar of equals.
- Bulk selection uses a real checkbox column with a sticky material bar that appears on selection: `3 selected · Deliver · Reject`. Reject requires a reason in a sheet, because the data model requires a remark and a bare confirm would fail server-side.
- `Deliver` is primary ink. `Reject` is a quiet red text button, never a red fill.

## 8. Student surface (phone)

- One column, 16px gutters, 48px controls, thumb-reachable primary action in the lower third.
- Course detail: the class cards, each with a state word. The check-in sheet is a material sheet from the bottom, grabbable, with the course name, one sentence of instruction, and one primary `Check in`.
- After a successful check-in: the points moment. `+10` at `--text-2xl` mono, the new balance, and the campaign name. One settle. Dismiss is a single quiet `Done`.
- Failure copy is specific, because the API's own errors are not: `This code has expired. Ask your teacher for a new one.` / `You are not enrolled in this class.` / `This class was already checked in.`
- Rewards: 2-up grid at 360px, 1-up below. Point cost and the student's balance always in the same view, so `insufficient_point` is never discovered after a confirm.

## 9. Banned

Drawn from what the source docs show the current system doing, and from the usual default reflexes.

| Banned | Because |
|---|---|
| Green rows or green ticks for check-in success | Eighteen green rows is noise. Weight carries it. |
| An amber or coloured rail per row | If the typography has to be rescued by a colour, the typography failed. |
| A density switch | A settings control that must be set before the tool works is a design failure wearing a feature's clothes. |
| A toast per scan | A room with 18 students produces 18 toasts. The counter and the row settle are the feedback. |
| Reordering the roster on check-in | The reader loses their place mid-scan. |
| Rounded or tinted QR modules, logo in the centre, gradient behind the code | Scanners fail. The QR is the product. |
| Leaving a dead QR on screen | The teacher projects it and nobody can scan. Explicit end state plus restart. |
| `window.prompt` for a point value | The current admin does this. It cannot be styled, cannot validate, cannot show the limit. |
| Status conveyed by colour alone | Colour-blind staff, projector wash-out, screenshots. Ring, check, word, weight. |
| Placeholder as label | Labels sit above the field, always. |
| Modal for a single field | Sheets for one-field edits. Dialogs only for destructive confirm. |
| Zebra striping, or a hairline under every row | Lines are a substitute for space. |
| Icons for view modes | Three invented glyphs nobody can read. There are no view modes any more. |
| Emoji in product copy | Thai institutional context, and the tone is an instrument. |
| Em-dash anywhere | House rule. Hyphen or restructure. |
| Purple, gradients, decorative glass, glow | Nothing here is a launch page. |
| Illustration in empty states | An operations tool states the next action in words. |
| A stat card grid on every screen | Stats belong where a decision needs them. |
| Fake-precise metrics (`99.2% accuracy`) | Nothing measured it. |
| A webfont that imitates the system | Ship the system's own. |
| Uppercase or italic Thai | The script has neither. |
| Paginating 53 rows | A delay with no benefit at this scale. |
| Hover-only actions | Half the users are on a tablet. |
| A pulsing live dot | Decoration pretending to be information. |

# Clickable Affordance — Staff UI Implementation Plan

Status: IMPLEMENTED 2026-12-09 — owner approved all recommendations (D1–D6). Phases A–F landed and verified live on :8080 (build index-D88OoLAK).
Date: 2026-12-09
Scope: staff surfaces — app shell, all staff routes, shared staff primitives
(shared/ui/button, dialog, form, file-controls, async). The student pocket
is out of scope except where it shares a primitive (BottomDialog/Sheet,
global press styles); flagged where relevant.

## 1. Evidence (code scan, 2026-12-09)

Inventory method: grep of every <button>, <Link>, <a>, onClick and hover:
across staff routes + shell, then reading each site. ≈34 raw buttons and
≈22 raw links in staff scope. Headline defects, with the owner's examples
first:

1. Room header (routes/room.tsx): "Absences" and "Courses" are bare
   text-sub/text-secondary words, identical in style to the static
   metadata beside them ("Class Attendance 1 · 10 points per student").
   "End class" is red text with no border, box, or padding — in this
   system red text elsewhere means an error message (role=alert), so a
   destructive action is dressed as a status label. Nothing at rest
   says any of the three is pressable; the only cues are hover colours
   that never fire on touch.
2. Absences (routes/absences.tsx): "Add note"/"Edit note" and "Ledger"
   are bare tealdeep/secondary words in a row of static text (names,
   W-codes). "Back to the class" is a bare tealdeep word — good copy,
   no back affordance (no chevron, no button shape).
3. Same job, three styles: Export CSV is a bordered button in Absences
   and TemplateLink (file-controls), blue text in Points and
   Redemptions, and grey hover-only text in Ledger.
4. Destructive-as-label syndrome: Terminate (students), Archive
   (admin courses), Remove (enrol), Deactivate (staff), Delete (roles,
   styled Button quiet = muted text — looks disabled), End (account
   sessions), Delete preset (points). All are bare red/muted words.
5. Edit everywhere is a bare secondary word (campaigns, students,
   rewards, admin courses) sitting next to static secondary metadata —
   indistinguishable at rest. Campaigns even mixes styles in one row:
   "Give points" is a bordered button, "Edit" beside it is bare text.
6. Navigation links signal by colour alone (tealdeep text: Ledger,
   Sessions, back links, Clear the search, Try again, Show a new code
   now). This violates this product's own locked rule: no colour-only
   state. On touch there is no hover to rescue it.
7. Rows are inconsistent: Courses rows navigate on tap anywhere;
   Students rows look identical but only the small "Ledger" word works;
   Balances rows (points) navigate only via the name, hover-only cue;
   Redemption queue rows select only via a 20px checkbox.
8. Filter chips (campaigns kind, rewards subnav, redemptions status,
   ledger months) are borderless text when inactive — they read as
   labels, not controls. The check-in page's ViewTab is the honourable
   exception (segmented track + sliding surface pill) and proves the
   better pattern already exists in-house.
9. MobileBar active tab is colour+weight only (tealdeep text on white)
   — again colour-only state, on the primary staff phone navigation.
10. Icon-only controls without a visible label: rail toggle (borderless
    glyph, now 44px), collapsed rail items (title tooltip = hover-only;
    touch users never see a label unless they find the toggle), room
    award "+" (bordered box saves it; meaning still must be inferred).
11. BottomDialog has no visible close affordance (no X, no handle);
    exit relies on the Cancel button inside each usage. Fine on mobile,
    undiscoverable on desktop where bottom sheets are not the platform
    convention. (Student Sheet has the opposite defect: a drag-handle
    graphic with no drag gesture behind it — a false affordance.)

What already works and should be extended, not replaced: Button
primary/secondary/danger (filled/bordered, roles Edit button proves the
row-action pattern), bordered Mark present and TemplateLink/Import
controls, inputs/selects with borders and focus rings, check-in
ViewTab segmented control, BulkBar container, whole-row course links,
focus-visible outlines, 44px touch targets from the interaction pass.

## 2. Design principles (Apple translated to this admin)

- Familiarity: things that look the same must behave the same, in the
  same place. One job = one style, everywhere (Export, Edit, back).
- Wayfinding: every screen answers at rest — where am I, what can I do,
  how do I get out. Back is a labelled, chevroned control; actions look
  pressable before they are pressed.
- Mapping: a control sits with what it affects and resembles what it
  does. A destructive verb gets a stop-shaped (bordered red) control,
  not an error-coloured word.
- Feedback: recognisable at rest, confirmed on press (already shipped),
  never hover-dependent — staff primary devices are touch.
- Simplicity, not minimalism: hiding affordance to look clean is not
  simple; a clear border or underline removes a decision.
- Own locked rule: never colour-only. Every clickable state needs a
  second channel: shape (border/pill), underline, chevron, or weight+bg.

## 3. Target affordance language (the system)

Five tiers. Every clickable thing in staff belongs to exactly one tier;
the tier is visible at rest, without hover.

- Tier A — Primary action: filled Button (existing primary/danger).
  One per screen/dialog region.
- Tier B — Secondary action: BORDERED pill button. For row actions
  (Edit, Add note, Reset password, Activate…) and toolbar actions
  (Absences, Export). Shape carries it; colour stays ink.
- Tier C — Destructive quiet action: BORDERED red-outline pill
  (dangerQuiet gains a border + redsoft hover). End class, Terminate,
  Archive, Delete, Remove, Deactivate, End session. Red word + red
  shape = pressable stop; red bare text remains reserved for errors.
- Tier N — Navigation link: tealdeep, font-medium, UNDERLINED
  (underline-offset-4), min-height 44px hit area. Two forms:
  standalone TextLink (Ledger text links, Clear the search, Try again
  alternatives, Show a new code now) and BackLink (ChevronLeft icon +
  "Back to X" copy) for leaving a detail page.
- Tier S — Segmented/filter: pill chips with a border always.
  Inactive: border-line, surface bg, secondary text. Selected:
  tealsoft bg + tealdeep/40 border + tealdeep semibold (shape + colour
  + weight). Generalises the check-in ViewTab and fixes MobileBar
  active (tealsoft pill instead of colour-only text).
  Tracked-group amendment (2026-12-10): single-select groups in one
  track (Segmented, shared/ui/segmented.tsx) use a neutral selected
  tile instead -- bg-surface + shadow-control + semibold ink on a
  bg-subtle pill track (border-line, p-1) -- generalising the
  check-in ViewTab. Fill + weight carry state; hue does not.
  Standalone/nav chips keep the tealsoft form above.
- Quiet (existing Button quiet, muted text): ONLY inside dialogs as
  the partner of a filled commit (Cancel/Keep next to Save/Delete).
  Banned as a standalone row/screen action — muted text reads disabled.
- Floating surfaces (2026-12-10): bottom sheets/dialogs use
  rounded-t-3xl + shadow-sheet (BottomDialog == Sheet, one recipe).
  Future popovers/menus: rounded-2xl + shadow-float card, rows inset
  with a rounded-lg hover wash (p-1); row anatomy = muted 16px icon
  + label + right-aligned mono meta, optional muted footer meta line.
  The MenuRow component is deferred until a real menu ships --
  anatomy recorded here, not built unused.

Disclosure: list rows that navigate to a detail get a ChevronRight at
the row's end (and the whole row tappable). Rows that do not navigate
get no hover change and no chevron. One rule per list type.

Icons: a small inline set (ChevronLeft, ChevronRight, Download, Xmark),
16px, stroke 1.8, currentColor — the rail icon language. No icon library.

## 4. Primitive changes (Phase A — the leverage point)

1. shared/ui/button.tsx
   - dangerQuiet: add border (border-red/50) + hover bg-redsoft.
     One-line change fixes BulkBar Reject and every future Tier C use.
   - Add size xs (h-11 below md, h-8 at md+, px-2.5, text-sub) — the
     documented row-action size, between current sm (px-4, too wide
     for four-action rows) and today's invisible text hit areas.
   - Document tier rules in the file header (when quiet is allowed).
2. New shared/ui/link.tsx
   - TextLink: renders <Link> (to) or <a> (href); Tier N classes;
     min-h-11 inline-flex items-center.
   - BackLink: ChevronLeft + label, Tier N without underline? — NO:
     underlined too. One learnable rule: standalone nav links are
     underlined. BackLink differs only by chevron + "Back to ..." copy.
3. New shared/ui/icons.tsx: ChevronLeft, ChevronRight, Download, Xmark.
4. Chips: extract chipClass(active) shared by campaigns Filter, rewards
   SubTab, redemptions filters, ledger months (Tier S classes above).
   Keep each site's aria-pressed/aria-current semantics untouched.
5. shared/ui/dialog.tsx: optional visible X (Dialog.Close, 44px icon
   button, top-right, aria-label Close); content gets pr-14 when shown
   so titles never collide. Default on for BottomDialog; form dialogs
   keep their Cancel as well (X near title, Cancel with the actions —
   no mapping ambiguity).
6. shared/ui/file-controls.tsx: TemplateLink gains Download icon and
   becomes the canonical export-button style (bordered, h-11/h-9);
   all Export CSV anchors adopt its exact classes.

Tests: extend button.test.tsx (dangerQuiet border class, xs size
height classes); link/chip visual classes are covered by existing
route tests asserting roles/hrefs (courses, admin-courses).

## 5. Per-surface changes (Phases B–E)

Phase B — shell + global links (small, high visibility)
- shell: toggle becomes bordered icon button (border-line, hover
  border-muted) so it reads pressable; Sessions -> TextLink; Sign out
  -> Tier C quiet? NO — sign out is not destructive: bordered
  secondary xs button (stop borrowing hover:red for it). MobileBar
  active item: tealsoft pill bg (Tier S). Collapsed rail: keep icons
  (source-admin fidelity) but add a visible section behaviour: title
  stays; first-visit hint is out of scope — flag as accepted trade-off.
- BackLink sites: absences ("Back to the class"), ledger ("Students"
  -> "Back to Students"), enrol page ("Courses" -> "Back to Courses"),
  room gate action ("Back to courses"), router error ("Back to
  courses" already copy-perfect, restyle only).
- Exports unified to canonical bordered style + Download icon:
  points, redemptions, ledger (absences/TemplateLink already there).
- async Try again -> Button secondary sm (it is an action, not prose).
- Clear-the-search buttons (courses, rewards, redemptions) -> TextLink
  style (underlined tealdeep button-as-link look; keep <button>).

Phase C — room + absences + courses (owner's named examples first)
- Room header becomes a toolbar: Absences (Tier B secondary xs,
  link-button), End class (Tier C dangerQuiet xs), Courses (Tier N
  underlined link). Closed/not-started header: Courses -> BackLink.
- Roster: Undo -> Tier B secondary xs (Mark present already Tier B);
  award "+" keeps bordered box, gains title=n/a (touch: none) — keep,
  context (points column + header) carries it; note in QA screenshots.
- QrPanel "Show a new code now" -> TextLink underlined (44px kept).
- Absences: Edit/Add note -> Tier B xs; Ledger -> TextLink; back ->
  BackLink. Export already Tier B — keep.
- Courses list: row gains active:bg-subtle press wash (touch cue);
  Open room pill already Tier B-shaped — align admin page to it
  (tealsoft tint pill, same words). Clear search per Phase B.

Phase D — admin lists & rows (the long tail, mechanical)
- admin-courses rows: Open room (tealsoft pill link), Enrol/Edit ->
  Tier B xs, Archive/Restore -> Tier C xs (Restore -> Tier B xs);
  allow the row to wrap actions under the name below md. Name row:
  add ChevronRight after the name block (disclosure that row tap
  navigates) in muted colour; keep stretched-link mechanics.
  Enrol page: Add -> Tier B xs, Remove -> Tier C xs, Ledger -> TextLink.
- admin-students rows: whole row navigates to ledger (D2) with
  ChevronRight; delete the Ledger word-link; Edit -> Tier B xs,
  Terminate -> Tier C xs, Reactivate -> Tier B xs.
- admin-campaigns rows: Edit -> Tier B xs (matches Give points);
  award-sheet "Close" text button -> Tier B xs; student pick buttons
  in award sheet (319/339) -> Tier B xs (verify context in build).
- admin-staff rows: Deactivate -> Tier C xs, Activate -> Tier B xs,
  Reset password -> Tier B xs. Role <select> already bordered — keep.
- admin-roles: Delete (quiet) -> dangerQuiet xs (bordered via Phase A);
  Edit already Tier B — keep. Confirm-delete pair already filled/quiet
  in-dialog — keep.
- rewards rows: Edit -> Tier B xs. RewardRow state dot+word untouched.
- points: Balances rows -> whole-row Link + ChevronRight (stretched
  pattern from admin-courses; name link keeps focus ring); presets:
  Delete -> Tier C xs, Keep -> Tier B xs (dialog-inline pair, not
  banned-quiet because it partners a commit), Confirm delete ->
  danger xs. Movement pagination already Tier B — keep.
- redemptions: QueueRow becomes tap-to-select when awaiting (li
  onClick toggles; checkbox remains the SR/keyboard control;
  cursor-pointer + active:bg-subtle); Load more -> Tier B xs button;
  BulkBar auto-fixes via dangerQuiet border.
- account: End session -> Tier C xs (dangerQuiet).
- ledger: month chips via Phase A chipClass; Adjust already Tier B.
- audit: selects are already bordered — no change (evidence of the
  target look). login: Button + bordered inputs — no change.

Phase E — segmented + dialog close rollout
- Apply chipClass at the four sites; MobileBar active pill; verify
  check-in ViewTab unchanged (reference implementation).
- BottomDialog X on (default) — check every usage screenshot:
  ConfirmDialog, award/manual sheets, reject sheet, permission sheet,
  account end-session, import-result dialog.
- Student Sheet handle: separate decision (D5) — implement drag or
  remove the graphic. Not staff-blocking.

Phase F — validation gates (per phase landing)
- typecheck + full tests + build + bundle budget after each phase.
- Screenshot matrix: every staff route at 360 / 768 / 1280, archived
  with the phase note. Touch-only recognisability pass: with hover
  disabled (touch emulation), every clickable must be identifiable at
  rest — walk the inventory in section 5 as a checklist.
- Keyboard: Tab reaches every new control; focus ring visible
  (global rule); Dialog X reachable and labelled; Escape still closes.
- Grep gate: no staff clickable relies solely on hover: or colour —
  review remaining hover: list (should be only enhancements on
  already-shaped controls: bordered buttons, rows with chevrons).
- Deploy to 8080 per phase (frontend rebuild + Go binary restart),
  owner spot-checks on a real phone (LINE/Safari WebKit quirks have
  bitten before — dots/motion reports were device-specific).

## 6. Acceptance criteria

1. At rest, no hover, every staff clickable is identifiable by shape,
   underline, chevron, or fill — verified by the Phase F walk.
2. No colour-only state remains (MobileBar active, bare tealdeep
   links, red-text actions all gain a second channel).
3. Same job, same style: Export ×5, Edit ×5, back links ×6, row
   disclosure ×4 lists — one treatment each.
4. Destructive quiet actions are bordered (Tier C); bare red text in
   staff routes exists only as error text (role=alert).
5. Quiet variant appears only inside dialogs beside a commit.
6. 44px touch targets preserved (xs size) at mobile widths; desktop
   density unchanged (h-8).
7. No new hues, fonts, deps, or bundle growth beyond inline SVG;
   entry gzip stays within 180000 budget.
8. Screen-reader names unchanged or improved (icon glyphs aria-hidden;
   BackLink text carries the destination; chevrons aria-hidden).

## 7. Effort, order, risk

Phase A primitives: M (button.tsx, 2 new small files, dialog X).
Phase B shell/links/exports: M (mostly class swaps at ~20 sites).
Phase C room/absences/courses: S–M (owner's examples, do first after A).
Phase D admin rows: L (mechanical, ~25 sites, per-file screenshots).
Phase E chips/dialogs: M. Phase F is per-phase, not a big-bang.

Each phase lands independently shippable (build + deploy 8080).
Risks: four bordered actions crowd admin-course rows on phones
(mitigation: xs px-2.5 + wrap under name below md); underline noise in
dense rows (mitigation: underline only standalone nav, never row
actions); source-admin fidelity (owner may prefer bare text links —
that is D1, decided explicitly, not by drift).

## 8. Decisions needed from owner

D1 Row actions: bordered xs buttons (RECOMMENDED — shape affordance,
   matches roles/Mark-present precedents) vs underlined text links
   (quieter, still colour+underline reliant, targets shrink).
D2 Students rows: tap row -> ledger with chevron, remove "Ledger"
   word-link (RECOMMENDED — one row rule across Courses/Students/
   Balances) vs keep explicit Ledger link only.
D3 Exports: bordered button + Download icon everywhere (RECOMMENDED —
   matches absences/TemplateLink today) vs underlined text link.
D4 Dialog X: add visible close to BottomDialog (RECOMMENDED for
   desktop) vs Cancel-only as today.
D5 Student Sheet drag handle: remove the graphic until a real drag
   gesture exists (RECOMMENDED — false affordance) vs implement
   swipe-dismiss now (student-scope task, larger).
D6 MobileBar active: tealsoft pill (RECOMMENDED — kills the last
   colour-only nav state) vs keep text-only.

Out of scope: student pocket redesign (shares TextLink/chip primitives
in a later pass), information architecture changes, dark mode,
new icon library, any backend work.

## Implementation record (2026-12-09)

- Phase A: Button dangerQuiet bordered + size xs + exported buttonClass; icons.tsx (ChevronLeft/Right, Download, Xmark); link.tsx (TextLink, BackLink, ExportLink, textLinkClass); chip.ts chipClass; BottomDialog X close (44px); student Sheet decorative handle removed (D5).
- Phase B: shell toggle bordered, Sessions -> TextLink, Sign out -> secondary xs, MobileBar active -> tealsoft pill (D6); exports unified (points, redemptions, ledger, absences + TemplateLink via ExportLink); BackLinks (absences, ledger, enrol, room gate); Try again -> secondary Button; Clear-search -> underlined link style.
- Phase C: room header toolbar (Absences secondary link-button, End class dangerQuiet, Courses TextLink); roster Mark present/Undo -> Button secondary xs (Undo pending); Show a new code now -> underlined; absences Edit note bordered + Ledger underlined; courses row active wash + Open room pill unified (tealsoft pill both lists).
- Phase D: admin-courses actions xs (Open room pill, Enrol/Edit secondary, Archive dangerQuiet/Restore secondary, enrol Add/Remove/Ledger), name chevron, row wraps below md; students whole-row -> ledger + chevron (D2, wcode/balance hidden below md), Edit/Terminate/Reactivate xs; campaigns Edit/Close xs + chip Filter + award pick hover/chips; staff Deactivate/Activate/Reset xs; roles Delete dangerQuiet xs; rewards Edit xs + SubTab chip; redemptions chips + Load more secondary xs + QueueRow tap-to-select; points balances whole-row + chevron, presets xs (Confirm delete filled danger); ledger month chips; account End dangerQuiet xs.
- Phase E/F: chipClass at all four sites; dialog X verified live (44x44, closes); grep gates clean (no hover:text-tealdeep leftovers; bare red text only role=alert errors; remaining raw buttons all carry tier classes). Live verified: room header computed borders/underline, absences + admin-courses + students screenshots at mobile width, students row tap -> ledger, points preset create->Delete->Confirm delete (filled red, row deleted) -> exercised end-to-end (this exposed and fixed a previously dropped onClick on the preset Delete button).
- Tests: 68/68 (new: link.test.tsx tiers, button dangerQuiet/xs + buttonClass, admin-students row pattern, room ops endpoints). Bundle 167999 gzip within 180000.
- Not live-verifiable with seed data: redemptions QueueRow tap-to-select and BulkBar rise-in (awaiting queue empty in seed) — code + classes in place; recheck when real redemptions exist. Desktop-width visual pass not done in-browser (viewport is phone-width); desktop density preserved by the md: classes (h-8/xs) and verified by computed styles at mobile width only.

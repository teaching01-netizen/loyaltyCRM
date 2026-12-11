# Student Home — high-end feel, optimized spec

Date: 2026-12-11 · Status: IMPLEMENTED 2026-12-11 (Phases 1-2 + polish); D2/D4/C5 superseded same day by 2026-12-11-student-home-course-first-design.md (course-first v2) - motion, tokens, and gates below still stand · Scope: signed-in student Home only (`web/src/routes/student-home.tsx` + the primitives it already uses). Rewards, Bag, course detail, and check-in arrival are out of scope except where a shared primitive changes behaviour identically.

## 1. Thesis

Home feels cheap today for one reason: **every block is the same white bordered card at the same weight**, so nothing is the hero — wallet, Today card, Almost-there, pickup, and course list all compete at equal loudness. The fix is not more decoration. It is the locked Native Instrument rule (doc 06 §2.1) actually applied: **one loud thing (the wallet), everything else a quiet ledger**, with Apple-grade physics on the few things that move.

Steve Jobs / Apple translation used here: respond on touch-down, springs not durations, motion only when state changes, and continuity (a thing that moves on screen returns along the path it came). Rich micro-interaction = many small *state* animations, zero decoration animation.

## 2. Evidence (verified in source, 2026-12-11)

- **Live is not knowable in time to design around.** Server sets `live` only when a teacher opens the room (`Room.Open`, `internal/service/attendance_room.go:59`); the student client learns it via `GET /student/me` polling every 20s while Home is mounted, + refetch on focus (`web/src/shared/student-data.tsx:120`). A class whose teacher never opened the room stays `scheduled` mid-lesson.
- **Current Home gates Scan on that unreliable flag:** wallet quick-scan renders only when `liveNow.length === 0` (`student-home.tsx`, points section), delegating to the live card's button. Two Scan buttons exist in different states; the flag decides which.
- **Card monotony:** wallet, `SessionCard`, Almost-there, pickup, and courses all use `rounded-2xl border-line bg-surface shadow-card`. Equal weight = no hierarchy.
- **Type debt (doc 06 §2.2, still open):** Home body/metadata is mostly `text-base` = 13px — staff density on a corridor surface. Pocket target is 17px body / 15px quiet minimum for anything a student must read to act.
- **Motion assets already owned:** `motion` v15 installed (`web/package.json`); sliding-pill pattern with spring 420/36 at `checkin.tsx:242`; check-in count-up at `checkin.tsx:326`; tokens `--ease-spring`, `animate-rise-in`, `animate-balance-in`, `animate-dialog-in` in `theme.css`. No new dependency is needed or permitted.
- **Deliberate non-goals already in code:** solid tab bar, no blur over scroll (`student.tsx` StudentTabs comment — low-end LINE webviews); no page transition on tab navigation (`StudentShell` comment). Both stay.

## 3. Locked decisions

| # | Decision |
|---|---|
| D1 | **Live is decoration, never structure.** Layout, ordering, and the hero are identical whether a session is `live`, `scheduled`, or the poll is stale. A fresh `live` may show a dot on a timeline row; nothing reorders, swaps, or moves when status flips. |
| D2 | **Wallet is always the hero.** One dark, flat, solid card (existing `rail` charcoal token, no gradient, no blur) at the top on every Home state. Balance is the loud number; Scan lives inside it (D3). |
| D3 | **Exactly one Scan action, always present, never gated on `liveNow`.** The server validates the token at scan time, so Scan cannot lie even when status is stale. Current conditional wallet-scan is deleted; the live card's duplicate Scan goes with the timeline redesign (D4). |
| D4 | **Today is a schedule timeline, not cards.** Rows sorted by `starts_at` (local date), each: mono time · course · points · presence mark. Checked-in state (from the student's own ledger record — trustworthy) mutes the row with a drawn check. Scheduled rows are neutral (`Today · 13:00 · +20 pts`); delete the `Not open yet` promise-box, which claims knowledge we do not have. |
| D5 | **Type floor on Home:** greeting 20px semibold; hero balance 56px (new token `--text-hero: 3.5rem`, hero-only); row titles 17px (`text-lg`); secondary/metadata 15px (`text-md`) minimum for anything actionable; 13px survives only for non-action mono metadata (W-code, timestamps). No webfont; system faces stay (locked). |
| D6 | **Motion budget — three classes only.** (a) Press feedback: instant, on pointer-down. (b) State morphs: check draws, segment fills, badge pops, live dot fades in. (c) Entrance: wallet hero only, first mount only. Everything else renders instantly. No hover, parallax, blur, confetti, or goo effects — ever. |
| D7 | **Reuse before new primitives.** Tab pill copies the proven `checkin.tsx` spring; press feedback stays CSS (`active:` + 140ms `ease-spring` transform — compositor-only, zero JS cost); `motion` imports stay in Home-route files where possible so the shared pocket chunk does not grow (see §7 bundle gate). |
| D8 | **Header demotes Sign out.** Greeting-by-time + date + W-code replaces Avatar+name+Sign-out-button. Sign out moves to Bag (already the account surface). Avatar component itself is untouched (used elsewhere). |

## 4. Component specs (the six)

### C1 — Fluid tab pill · `shared/ui/student.tsx` (Tab)
- Active background glides via a measured CSS pill (offsetLeft/width of the active link, transform transition 240ms on the `ease-spring` token — same physics family as `checkin.tsx:242`'s spring). Deviation from the motion `layoutId` draft, recorded at implementation: `student.tsx` feeds the entry-adjacent pocket frame and the bundle budget keeps the motion library out of it (providers.tsx comment); measured-transform achieves the same glide at zero bundle cost.
- Bag badge: `key={bagCount}` remount with spring pop (scale 0.6→1, damping ~15, slight overshoot — the one overshoot allowed in the system, on a badge only).
- Reduced motion: `MotionConfig reducedMotion="user"` (already the pocket pattern in `student-panels.tsx`) snaps the pill instead of sliding it.
- A11y: unchanged (`aria-current` from NavLink; badge text via existing sr-only `badgeText`).

### C2 — Spring press (Scan + Redeem + rows) · existing CSS, no new code path
- Buttons: existing global `button:active` scale(0.97) + `PrimaryButton` active scale, 140ms `ease-spring`, transform/opacity only. Add an `onHero` variant to `PrimaryButton`: `bg-tealdeep text-surface hover:bg-tealdark` (white on `#0f62c4` holds AA; `#3a83f7` fill does not).
- Links/rows: add `active:bg-subtle` + chevron `group-active:translate-x-0.5` (100–140ms). On touch there is no hover — press-down highlight *is* the affordance (doc 09).
- Explicitly rejected: `motion` `whileTap` wrappers per-button (JS cost, no felt difference over CSS at 140ms), ripple, goo/liquid press (Squint Liquid Bubble Buttons — toy register).

### C3 — Presence mark · new, in `shared/session-card.tsx` (beside SessionCard, which course page keeps unchanged)
- 24px SVG: unchecked = empty ring (`stroke-line`); checked = filled ink circle + white check.
- Morph: `motion.path` `pathLength` 0→1 spring (stiffness ~300, damping ~25) **only when the row flips unchecked→checked while mounted** (track previous prop in a ref). Rows that mount already-checked (history) render filled instantly — no replay of old news.
- Decorative (`aria-hidden`); the row text says "Checked in" as today. Colour never carries state alone (locked rule): ring vs filled-check shape carries it.

### C4 — Segmented class progress · new, in `student-home.tsx` (wallet footer)
- Derivation (client-side, no API change): `remaining = nearestReward.points − balance`; `perClass` from catalogue `per_class_points` (exposed as `perClassPoints` from `useStudentPocket`); `classesAway = perClass > 0 ? ceil(remaining / perClass) : null`; `totalClasses = ceil(reward.points / perClass)`.
- Segmented when `totalClasses ≤ 10`: one segment per class in the reward's full price, filled = `floor(balance / perClass)`. (Correction to the first draft's "filled = total − classesAway", which was undefined when total was itself classes-away.) Otherwise (unknown per-class, or >10 classes — doc 05 rule: "27 classes" is also a wall) render the linear `ProgressBar` (dark variant) + points copy. Distance copy names classes only when `classesAway ≤ 5`, else points.
- Motion: segments fill with 40ms stagger, `scaleX` spring, on mount and when filled-count changes. On the dark hero: filled `bg-surface`, empty `bg-surface/25`, 6px tall, 4px gaps, pill radius.
- A11y: keep `role="progressbar"` + `aria-valuenow` (percent) + label from existing `ProgressBar` semantics; segments are visual only.
- Balance number itself keeps existing `BalanceNumber` rise-swap (160ms). **No count-up on Home** — an optimistic balance must not perform precision it does not have; count-up stays only on the check-in arrival moment.

### C5 — Timeline row · replaces SessionCard *on Home only* · `student-home.tsx`
- Layout: `[time mono 15px] [presence mark] [course 17px / session+points 15px secondary] [live dot if status=live]`. Rows separated by space + hairline, not individual cards/shadows.
- The row's Scan affordance is removed — the one wallet Scan (D3) is the only scanner entry on Home. Tapping a row still navigates to its course page (existing behaviour for course rows; today rows were never links — keep them non-links to avoid a second meaning).
- Checked-in rows: presence check (C3) + muted text + `+N` earned. Live rows: teal dot + "Live" word only when a fresh poll says so (D1); position/size identical either way.
- Empty day: keep existing `CalendarSpot` empty state, upgraded to D5 sizes.

### C6 — Drag-dismiss scanner sheet · Phase 3, optional · `shared/ui/qr-scanner.tsx` / `sheet.tsx`
- Deferred until Phases 1–2 verified. Spec when built: sheet follows finger 1:1 (`drag="y"`, elastic 0.1), dismisses past velocity/offset threshold, springs back otherwise; Radix focus-trap + Escape unchanged. Reference: Squint Pull-down Menu (Daniil) for the feel; Pixlpin Apple Fluid study (Oly) for morph continuity principle.
- Gate: only if it does not regress the bundle check (§7) — `sheet.tsx` is shared with staff surfaces.

## 5. Home layout (final, all states)

1. Greeting line: time-aware greeting + name (20px), date · W-code mono (15px) beneath. No Sign out here (D8).
2. **Wallet hero (dark, always):** brand row (WarwickMark small + W-code mono right) → balance 56px + "points" → segmented progress or linear bar + distance line ("2 classes to Notebook" ≤5, else "20 more points") → Scan primary button (full width, always) → Redeem quiet link row.
3. Pickup alert row — only when awaiting > 0 (existing strip, restyled as a pressable row per C2; moved above Today because it is time-sensitive).
4. Today timeline (C5) — only when today has sessions; else one quiet line "No classes today".
5. Your courses — existing grouped list, restyled to D5 sizes + C2 press states. Next-session line unchanged.
6. Tab bar with fluid pill (C1).

## 6. Motion values (single source; no component invents its own)

| Motion | Where | Spec |
|---|---|---|
| Press | all pressables | scale 0.97 (buttons) / bg shift (rows), 140ms `ease-spring`, pointer-down |
| Tab pill slide | C1 | spring stiffness 420, damping 36 |
| Badge pop | C1 | spring stiffness ~500, damping ~15 (overshoot allowed) |
| Check draw | C3 | spring stiffness ~300, damping ~25, on flip only |
| Segment fill | C4 | stagger 40ms, scaleX spring stiffness ~260 damping ~30 |
| Balance swap | existing | `animate-balance-in` 160ms rise+fade |
| Hero entrance | wallet | `animate-rise-in` 220ms, first mount only (no tab-switch replay) |
| Live dot | C5 | fade in 200ms when poll reports live; static otherwise (no pulsing — an unreliable signal does not get to pulse) |

Reduced motion: all transforms/layout/springs collapse via `MotionConfig reducedMotion="user"` + the existing `prefers-reduced-motion` CSS block; state changes appear instantly with correct final rendering. Press feedback under reduced motion becomes the existing opacity dim.

## 7. Performance & bundle gates

- Compositor-only properties (transform, opacity) for every animation. No `backdrop-filter`, no blur, no shadow animation.
- `motion` imports confined to `student-home.tsx`, `session-card.tsx`, and the Tab pill in `student.tsx`. Run `npm run build` (includes `scripts/check-bundle.mjs`) before/after; if the shared pocket chunk grows past the existing budget, C1 falls back to a CSS-transform pill (measured translateX) — spec decision recorded at implementation, not silently shipped.
- QR is untouched: pure black on white, zero radius (locked constraint).

## 8. Acceptance tests

Existing suite must stay green except the two intentional Home changes (wallet Scan now always present; Today rows lose per-card Scan):

1. Home with a live unchecked class: exactly **one** "Scan to check in" button (in wallet); no scanner in timeline rows.
2. Home with no live class: wallet Scan still present (regression guard for D3 — fails on today's code).
3. Checked-in today row shows filled check + "Checked in" + earned points; unchecked shows empty ring; scheduled row shows **no** "Not open yet" text.
4. Timeline order is by `starts_at` regardless of status mix (live/scheduled/checked interleaved by time).
5. Segmented progress: with `per_class_points` and ≤5 classes away, segments = classes away and filled = total − away; with >5 or unknown per-class, linear bar + points copy renders. `role=progressbar` aria values present either way.
6. Balance changes (redeem settle) → balance rise-swaps and segment fill updates; no count-up animation on Home.
7. Tab pill: active tab has `aria-current`; bag badge count + sr-only pickup text unchanged (existing `student.test.tsx` assertions).
8. Sign out no longer on Home; Bag sign-out still works.
9. Reduced motion: presence check renders final state instantly (no path animation); pill snaps.
10. `npm run build` + bundle check pass; `npm test` green; typecheck green.

## 9. File-by-file change list (implementation order)

| Phase | Files | Change |
|---|---|---|
| 1 | `web/src/shared/ui/student.tsx` | C1 pill + badge pop; D8 greeting primitives if needed; `onHero` variant on PrimaryButton (C2) |
| 1 | `web/src/shared/student-data.tsx` | expose `perClassPoints` (1 line) |
| 2 | `web/src/routes/student-home.tsx` | D2/D3 wallet hero, D4/D5 layout+type, C4, C5 timeline, delete live-gated scan + Almost-there card (absorbed into hero), pickup row restyle |
| 2 | `web/src/shared/session-card.tsx` | add `PresenceMark` + `TimelineRow` (SessionCard unchanged for course page) |
| 2 | `web/src/styles/theme.css` | `--text-hero` token; hero uses existing `rail` token |
| 3 | `web/src/shared/ui/qr-scanner.tsx`, `sheet.tsx` | C6 drag-dismiss (gated per §7) |
| — | tests | `student-home.test.tsx`, `student.test.tsx` updated per §8 |

No Go, API, schema, or copy-dictionary changes. No new dependency. No new hex values in components (tokens only — detector stays at 0).

## 10. References (credit)

- Apple Style Fluid UI Motion Study — Oly, via Pixlpin: https://pixlpin.com/d/apple-style-fluid-ui-motion-study (morph continuity principle)
- Liquid Bubble Buttons — Cristian Javier (@_crisjav), via Squint: https://squint.to/image/d_fty0sxqsqaqn (press-grow timing only; goo rejected)
- Liquid Glass Expandable Tab Bar — rit3zh, via Pixlpin: https://pixlpin.com/d/liquid-glass-expandable-tab-bar (expand timing only; glass rejected per low-end LINE constraint)
- Pull-down Menu Interaction — Daniil (@dzzgnr), via Squint: https://squint.to/image/d_syndm0hryk0n (C6 feel)
- Personal Finance App Components — kravetzzzz, via Squint: https://squint.to/image/d_0gwrvsi16h3g (dark-hero vs quiet-list hierarchy only)
- Wise home screens — via Pixlpin: https://pixlpin.com/apps/wise-gi8s?type=home (one balance, one primary action, plain list)

# Student pocket interactions — design

Date: 2026-12-09 · Status: approved (grilled decisions, §2) · Skill: `instacart-rappi-commerce-interaction-engineering`

## 1. Context

The commerce interaction skill (home → catalogue → product detail → cart → checkout → tracking) maps onto the student pocket as: Home = `/student`, Catalogue = `/student/rewards`, Product Detail = reward row (no detail today), Cart = `/student/bag`, Checkout = the redeem tap, Tracking = bag statuses. The QR token surface (`/checkin/:token`) shares the catalogue/bag panels.

Audit findings driving this work (verified in source, 2026-12-09):

- Balance truth is mirrored in four places: home query cache, `onBalance` callbacks into check-in state, per-route `useState` copies on rewards/bag pages, panel invalidations.
- Redeem is pessimistic with one global pending flag (`redeem.isPending`) disabling every reward's button; a double-tap fires two spends. The backend has no idempotency key (ledger design decision) — the client must serialize.
- Bag cancel uses `window.confirm` — unstyled, unmanaged focus, no undo.
- Reward `description` is sent by the catalogue API (`studentRewardRow.description`) and never rendered.
- Motion is CSS-only (140ms transitions + one inline `<style>` keyframe arrival in `checkin.tsx`); no tab-indicator glide, list exits, route transitions, or animated numbers.
- No scroll restoration; no frontend tests.

What already matches the skill and stays: semantic token layer (`theme.css`), shape-preserving skeletons, inline server-sentence errors, authoritative server balances, global reduced-motion CSS guard, 44px targets on primary controls.

## 2. Locked decisions

1. **Scope:** student pocket only (home, rewards, bag, check-in token surface, student login shell). Staff/admin untouched beyond global providers.
2. **Motion:** add the `motion` package (Motion for React). CSS keeps press/hover feedback; Motion owns presence/layout (sheets, tab glide, exits, numbers).
3. **Data:** one student data module — single server snapshot per surface, balance derived from it (no callbacks, no copies). Mutations optimistic with scoped rollback, serialized per surface via TanStack mutation `scope`.
4. **Redeem:** one-tap (no review step); undo = cancel in bag. Justified by skill §5.1: reversible + low severity → undo over confirmation.
5. **Bag cancel:** optimistic removal + Undo snackbar. `window.confirm` deleted.
6. **Reward detail:** bottom-sheet detail on row tap (image, description, exact cost, balance-after, redeem inside).
7. **Tests:** Vitest + Testing Library scenario tests (§7).

## 3. Architecture — `src/shared/student-data.ts` (new)

One module serves both surface bases (`/student`, `/checkin/:token`), preserving today's per-surface paths (no wire change).

```ts
export type StudentSurface = {
  base: string          // '/student' | `/checkin/${token}`
  profilePath: string   // bag+balance read path (`.../me` | '/student/bag')
  signedIn: boolean     // home snapshot exists only when signed in
}

export function useStudentData(surface: StudentSurface) {
  return {
    catalogue,   // UseQueryResult<StudentCatalogue>
    bag,         // UseQueryResult<StudentProfile>  (profilePath)
    home,        // UseQueryResult<StudentHome> | null
    balance,     // derived number
    redeem,      // UseMutationResult<{balance}, ProblemError, number>
    cancel,      // UseMutationResult<{balance}, ProblemError, StudentBagRow>
  }
}
```

- **Keys** go in the registry (`src/shared/api/keys.ts`): `studentCatalogue(base)`, `studentBag(base)`, home stays `studentHome()`. Panels' ad-hoc `['panels', base, ...]` keys are deleted.
- **Balance derivation:** catalogue snapshot first, then bag/profile, then home; `0` while pending. All three snapshots carry a balance field server-side; mutations patch all cached copies through one `applyBalance(caches, value)` helper so no surface can show a stale balance.
- **Mutation semantics (redeem):** `scope: { id: 'student:' + base }` serializes. `onMutate`: snapshot the three caches; patch catalogue (balance −cost, reward `redeemed: true`) and balances everywhere. `onSuccess`: apply the server's authoritative balance; invalidate bag + home (bag gains the row); catalogue stays optimistic-correct until its own refetch. `onError`: restore snapshots (safe whole-entry restore *because* scope serialization forbids interleaved writes — skill §10 caveat satisfied by construction), surface the server sentence inline via the existing `problemInThai` path.
- **Mutation semantics (cancel):** same scope. `onMutate`: remove the bag row, balances +row.points. `onSuccess`: apply server balance, invalidate catalogue + home, show Undo snackbar (`"ยกเลิกการจองแล้ว · คะแนนคืนแล้ว"`, action re-redeems the same reward through the same scope). `onError`: restore snapshots; inline error in bag; no snackbar.
- **Pending honesty:** panels derive per-item pending from `redeem.variables` / `cancel.variables` (only the tapped row spins). Optimistic≠confirmed is visible: pending row button shows spinner + "กำลังจอง…"; the reserved confirmation line still appears only after server success.
- **Check-in (home):** optimistic flip of `checked_in` in the home cache + "กำลังบันทึก…" note; **points are never optimistic** (scan/manual award can be refused server-side — the flip claims attendance, not points). Error rolls back + inline sentence. QR scan on the token surface stays pessimistic: the arrival (+N) shows server truth only.
- **Deleted:** `onBalance` props, route-level balance `useState` copies, check-in page's local balance mutation (identity stays local; balance reads from the module).

## 4. Snackbar — `src/shared/snackbar.tsx` (new)

Minimal external store (no new dep): `show(message, { actionLabel, onAction })`, auto-dismiss 6s, one visible at a time (new replaces old). Viewport mounted once in `Providers`, renders nothing on staff screens (never called there). `role="status"`, aria-live polite; action is a real button, keyboard-reachable before dismiss; enter/exit via Motion (opacity + 8px rise, 180ms). The snackbar complements — never replaces — the bag state change itself (§5.1).

## 5. Motion system

- `MotionConfig reducedMotion="user"` in `Providers` (skill §9.1). Existing CSS reduced-motion guard and global `button:active` press feedback stay.
- Tokens (code-level, consistent values): sheet spring `{ stiffness: 380, damping: 38 }`; tab indicator `layoutId` spring `{ stiffness: 420, damping: 36 }` (skill §9.3); list exit 200ms ease-out (opacity + height); snackbar 180ms; balance number crossfade (keyed `AnimatePresence`, 8px slide, 160ms — no count-up on chips); arrival count-up 0→N over 450ms ease-out **only** for the big check-in number, skipped under reduced motion (`useReducedMotion` → final value immediately).
- Arrival stagger moves from inline `<style>` keyframes to Motion variants (60ms stagger, as today).
- Tab glide applies to both tab systems: `StudentTabs` (bottom bar) and check-in `ViewTab` segmented control — distinct `layoutId`s, `aria-hidden` indicator, `aria-selected`/`aria-current` unchanged.
- Route changes: enter fade (opacity + 4px rise, 180ms) on pocket page roots. Exit route animations deferred (needs `AnimatePresence` around `Routes`; recorded limitation, §8).
- Scroll restoration: react-router `<ScrollRestoration />` in `Providers`. Focus: `StudentShell` moves focus to the page heading (`tabIndex={-1}`) on PUSH navigations only (`useNavigationType`); POP restores scroll without stealing focus.

## 6. Accessibility deltas

- Detail sheet: Radix Dialog focus trap + restore-to-row, `aria-labelledby` title, Escape closes, swipe-down dismiss is *not* custom-built (Radix + close button only — no gesture code v1).
- Pending buttons: keep `disabled` + visible state text ("กำลังจอง…", "กำลังบันทึก…"), not spinner-only.
- Touch targets: redeem buttons `h-10` → `min-h-11`; bag cancel `min-h-[36px]` → `min-h-[44px]`.
- Reduced motion: identical content and states; spatial animation removed via MotionConfig + CSS guard; count-up collapses to final value.
- Balance number changes are visual only (chip is not a live region — announcements ride the existing status lines).

## 7. Testing — Vitest + Testing Library (skill §15 mapped)

Setup: `vitest.config.ts` (jsdom), `src/test/setup.ts` (`@testing-library/jest-dom`), programmable `fetch` stub honouring `client.ts`'s Problem contract. `npm test` script added; typecheck + build unchanged.

Scenarios (all through the real module + panels, fetch stubbed):

1. Double-tap redeem → exactly one `POST .../redeem` (scope serialization).
2. Redeem in flight → only tapped row pending; others enabled; balance already moved optimistically.
3. Redeem success → server balance applied; reserved status line announced (`role="status"`).
4. Redeem failure (insufficient) → balance + row restored; server sentence inline; button re-enabled.
5. Cancel tap → card gone optimistically, balance refunded in cache, snackbar with Undo visible.
6. Undo → `POST .../redeem` for the same reward fires.
7. Cancel failure → card restored with reason.
8. Detail sheet: row tap opens (description + balance-after visible); Escape closes; focus returns to the row.
9. Home check-in: optimistic flip; failure flips back (points never claimed).
10. Reduced motion: same states/text render (content parity; no transform assertions).

Manual QA alongside: phone viewport pass (375px), OS reduced-motion toggle, keyboard-only pocket pass (skill QA14/QA15/QA19 pocket subset).

## 8. Out of scope (recorded)

Staff/admin surfaces (providers/tokens apply globally; no interaction redesign) · catalogue search (list is small; revisit if catalogue grows) · backend idempotency keys (client scope + ledger lock suffice; cross-device double-redeem of one reward = two legitimate spends when affordable) · realtime bag push + staleness label (bag refetches on mount/stale; label deferred) · route exit animations · swipe gestures (sheet drag, swipe-to-cancel) · reward description authoring (admin field exists).

## 9. Files

New: `web/src/shared/student-data.ts`, `web/src/shared/snackbar.tsx`, `web/vitest.config.ts`, `web/src/test/setup.ts`, scenario tests under `web/src/shared/`.
Modified: `web/package.json` (+`motion`; dev +vitest/@testing-library/react/@testing-library/jest-dom/jsdom; `test` script), `web/src/app/providers.tsx`, `web/src/shared/api/keys.ts`, `web/src/shared/student-panels.tsx` (rewrite against module), `web/src/shared/ui/student.tsx` (tab indicator, target sizes), `web/src/routes/student-home.tsx`, `student-rewards.tsx`, `student-bag.tsx`, `checkin.tsx`. `theme.css` unchanged.

## 10. Acceptance

- `npm run typecheck`, `npm test`, `npm run build` green; Go suite untouched and still green.
- No `onBalance`, no `window.confirm`, no `['panels', ...]` keys remain in `web/src`.
- Wire unchanged (no backend edits).
- Scenario tests 1–10 pass; manual QA pass recorded.
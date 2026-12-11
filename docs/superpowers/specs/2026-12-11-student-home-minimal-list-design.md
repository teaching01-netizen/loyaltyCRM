# Student Home, minimal one-list — design (v3)

Date: 2026-12-11 · Status: IMPLEMENTED 2026-12-11, amended same day (points card, §6) · Supersedes v2's Up Next hero, wallet strip, Today merger, and next-session ordering. Carried over from v1/v2: server `courses[]` aggregate (plus `seq` on `next`), motion budget, tokens, bundle gates, one-wallet.

## 1. Thesis

We do not know when classes start. Sessions may carry no `starts_at` at all; the only reliable truth in the data is the **sequence** — how many classes a course has, which were attended, which is next. A design based on clocks (agendas, Today/Tomorrow groups, next-by-time ordering) would be fiction. So Home speaks sequence: one list of the student's courses, dots per class in the cycle, "Class N of M" as the label. Start times appear only as opportunistic detail text when the data actually has one for today; they never affect layout or order.

## 2. Layout (final)

1. Greeting + date.
2. **Your classes** — one list, nothing else:
   - A live course (status live) expands at the top: name (link), Live pill (or "Checked in"), one meta line (session · live/checked · +points · teacher · today's time if known), dots + sequence label, and a full-width Scan button unless already checked in. Multiple live courses each expand.
   - Every other course is one quiet row (whole-row link): name, sequence dots, "Class N of M" (or "Finished"). Rows are alphabetical — same position every visit; live courses pin first.
   - Above 20 classes the dots become a slim progress bar; the words stay identical.
3. Frame top bar (all pocket pages): mark, permanent **Scan** button (lazy-loaded scanner — decoder chunk never enters the entry bundle), balance pill. No wallet block, no progress bar, no Redeem link on Home; spending lives on Rewards.

Deleted from Home vs v2: wallet strip, Up Next hero, more-today line, course cards' teacher/cycle/points lines, attended counts prose. History and per-course points live on the course page.

## 3. Accessibility commitments

- One `h1`, one `h2`; list semantics (`ul/li`), whole-row links with explicit `aria-label`s ("View details for …").
- Dots are `aria-hidden` decoration; state is carried by shape (filled / ring / centre-dot) *and* by the words "Class N of M" / "Finished" / "Live" / "Checked in" — never colour alone.
- All targets ≥44px (`min-h-touch`): rows, top-bar Scan and pill, live-row name link, primary button.
- Live course name is its own link (Scan button is never nested in a link).
- Focus-visible ring from the global rule on every interactive element; scanner dialog keeps Radix focus handling.
- Reduced motion: the only entrance (live card rise-in) collapses via the theme's reduced-motion block; no other animation depends on motion to convey state.
- Text tokens: secondary on surface/canvas meets the documented 5.8:1; no 13px actionable text on Home (15px floor, mono metadata excepted).

## 4. Performance commitments

- No new imports in the entry chunk: the top-bar scanner is `React.lazy` (decoder loads on first Scan tap, into the existing scanner chunk).
- Home ships no wallet/progress code any more (deleted, not hidden); bundle gate must not regress vs v2 (128,870 bytes initial gzip).
- Animations remain compositor-only (transform/opacity); dots render final state instantly.

## 5. Acceptance (verified 2026-12-11)

- Go: `seq` on wire `next`; existing aggregate tests green.
- Client: live-expanded scan + honest camera fallback; no in-list Scan when nothing live (top-bar Scan is frame-level); checked-in live row shows "Checked in" with no button; alphabetical order after live; dots count + "Class N of M"; today-time suffix only when `starts_at` is today; >20 bar fallback + "Finished"; empty state. 9 Home tests.
- Visual: seeded preview at :8081 — one live course expanded with Scan, top-bar Scan + pill, no wallet block, no hero.
## 6. Amendment — slim points card (owner-approved 2026-12-11)

Above the list, under the greeting: one slim surface card, whole-card link to Rewards. Balance at 28px, then one status line — redeemable count when affordable rewards exist, else distance to the nearest reward (classes within five, else points) with a thin progress bar, else "First class earns N points" at zero / "View rewards". Top-bar pill suppresses on Home only (card is the balance there). Accessible name spells balance + status + action. Verified by 3 new client tests + seeded preview screenshot.

## 7. Amendment — dots removed (owner feedback 2026-12-11)

Per-class attendance dots were removed: a visual code with no legend (‘what does each dot style mean?’) fails on sight. Replaced by a plain attended/total progress bar plus miss count in words (‘2 missed’). Live/next still conveyed by words (‘Live now’, ‘Class 6 of 8’). Verified with seeded demo student W999001 (5 courses, misses, finished course) at :8081.

## 8. Amendment — dots return, numbered (owner feedback 2026-12-11)

Plain dots were removed in §7 (unreadable without a legend), then restored at owner request in self-explaining form: each cell carries its class number, matching the adjacent "Class N of M" label; filled = attended, ✕ = missed, hollow number = upcoming, teal number = the class you are on (filled if live, ringed if next). No legend anywhere; >20 classes still fall back to a bar. Verified on demo student W999001 at :8081.

## 9. Amendment — no live state on Home (owner feedback 2026-12-11)

Two teal states (filled live cell vs ringed next cell) confused: cut to one. Home has no live concept at all — every course is a uniform alphabetical row; the single teal ring marks the next class in sequence (live or upcoming, indistinguishable by design: live arrives by 20s poll, the teacher's QR shows briefly, and class dates often do not exist in the data). The expanded live card and its Scan button are gone; scanning lives in the frame top bar and on the course page. Opportunistic today-time suffix removed with it. Server `live` state still sent; client maps it to next-up treatment only.

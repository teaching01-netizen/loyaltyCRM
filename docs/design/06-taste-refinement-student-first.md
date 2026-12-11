# 06 Taste refinement: student-promoted Native Instrument

**Date:** 2026-12-09. **Decision:** the owner asked to refine Native Instrument (00) for student-first use, judged on all surfaces. This document records the refined taste, the audit that produced it, and what deliberately did not change.

One line: **the same house, two rooms. The staff room is Native Instrument at desk scale. The student room is the Pocket — Native Instrument at corridor scale, in Thai, with one loud thing per state.**

This does not replace 00. It triggers 00's own escape clause: "If the tool ever becomes student-first, the phone view's warmth and larger type should be promoted to the whole product." The trigger has fired (landing is a student door, 05 s12; student home/rewards/bag shipped behind a second door, 05 s13). This document is the promotion, scoped honestly: warmth and scale are promoted to the student room only, because staff and room surfaces have different physics (projector, desk, keyboard) and promoting corridor scale there would break them.

## 1. The constitution (unchanged, all surfaces)

These survived the audit intact and stay locked:

1. **Tokens only.** No component carries a hex. Verified: zero hex literals in web/src outside theme.css; detector (impeccable v4.13.2, regex rules) reports 0 findings across 37 files.
2. **Two hues.** Blue only for pressable-or-live, red only for stop. Soft tints (bluesoft/redsoft) exist as functional fills for those two hues, not as a third palette.
3. **No colour carries state.** Ring/check/ink/words in the roster; a word, not a pill colour, for cycle state. Removing hue from a screenshot must leave the screen readable.
4. **Numbers are evidence.** Mono, tabular, signed values carry the sign. W-codes never truncated.
5. **The QR is the one staff-room loud object.** Pure black on white, quiet zone, zero radius, honest end states, never a silent blank.
6. **Motion is physics.** Feedback on pointer-down, springs approximated by the ease-spring token, sheets interruptible. Fixed durations survive only as 140ms colour transitions, which are feedback, not travel.
7. **Failure is a sentence in place.** Inline errors, persistent offline banner, partial-failure reporting with the failed selection kept. No toasts for outcomes.
8. **Thai rules.** Leading 1.6 body / 1.3 headings, never italic, uppercase or letter-spaced (enforced at :lang(th)), dates Buddhist-era on student surfaces, Gregorian API underneath.
9. **System type, no webfont.** Still true in code. Looped Thai remains a planned, route-scoped exception gated on evidence (section 4), not a shipped fact.

## 2. What the refinement changes

### 2.1 One loud thing per state (now a whole-product rule)

05 s11.1 stated this for students. It is the same rule as the roster ("the exception is loud, the normal is quiet"), so it now governs every surface explicitly:

| Surface / state | The loud thing | Everything else |
|---|---|---|
| Arrival (check-in lands) | The earned number, bare, no card | One class line, one quiet balance line, one reward-distance line |
| Student home | The class you can walk into now (or the balance as a wallet object) | Later classes recede, muted |
| Rewards | What you can redeem now; then the nearest reward and its distance | The catalogue as quiet rows with image slots |
| Bag | The voucher you are holding: name, place, date | Received items muted; cancel as a quiet red line inside the object |
| Room | The QR | Counter is display type but secondary; roster exception (not-yet-in) holds ink |
| Desk lists | A single primary action | Rows separated by space, no stat cards |

Distinction ratified by the audit: the arrival number is a **moment** (bare, uncarded — checkin.tsx complies, +76px over a single class line), while the home balance is a **wallet object** (bordered card is correct there, because a wallet is a thing you hold, not a moment). 05 s4.1's "no card" applies to the moment, not the wallet. The spec width for the moment number is ratified as 72-76px; code at 76px is within tolerance and is not churn.

### 2.2 The Pocket scale (ratified target, debt recorded)

Student surface: four sizes — 72-76 (moment), 20 (name), 17 (body), 15 (quiet). No 13px in a corridor.

Audit reality: 13px (text-sub) is still used for section labels and metadata across landing, home, rewards and bag. This is recorded as **known debt**, not silently ratified: labels at 13px in muted are the staff habit surviving in the pocket. Fixing it means a copy-and-size sweep of the pocket primitives (student.tsx label classes), which should happen in one pass with a Thai legibility check, not file-by-file. Until then the taste says 15px minimum for any sentence a student must read to act; 13px section labels are the tolerated exception, tracked here.

### 2.3 Language ownership (unchanged, now stated once)

Our copy is Thai on student surfaces, English on staff surfaces. School data keeps the language the school typed. One language per page; the page is never doubled. Errors on student surfaces are our Thai sentences over the server's stable codes (student-copy.ts), never server prose.

**Superseded 2026-12-09:** the owner reversed the language rule — all user-facing copy is now English on every surface (dates Gregorian en-GB via web/src/shared/format.ts), school data unchanged. student-copy.ts now exports studentProblemCopy with English sentences. The Thai typography rules above remain for any school-typed Thai data.

### 2.4 Distance, not number (promoted to a principle)

Rewards say classes-away within five, points beyond that, redeemable-now when affordable (student-panels.tsx nearest/affordable split complies). Pickup says a place and hours when configured, "ask at the office" when not. The four API fields in 05 s6 remain the config debt; the bag already degrades honestly.

### 2.5 Objects, not rows (pocket only)

Every reward carries an image slot (52px in lists), empty-url included, because a text row is not choosable. The near reward's progress is a quiet bar, not a gamified ring. Cancel lives inside the voucher object as a quiet red line, never as a repeated button column.

### 2.6 No gamification (hard refusal, restated)

No confetti, sound, streaks, leaderboard, mascot, illustration or progress rings on the student surface. The scan landing (check draws, counter ticks, row settles) remains the one moment of delight in the whole product, staff and student alike. Duplicate scan: one muted sentence, no second ceremony.

## 3. Audit by surface (2026-12-09)

| Surface | Verdict | Evidence |
|---|---|---|
| Room (teacher) | Holds | Display counter from tokens, QR states honest, award inline outcomes. Progress line uses an ease-linear 200ms drain — documented behaviour for a TTL drain, kept. |
| Courses / desk shell | Holds, one rule superseded | Sidebar now carries grouped destinations (Attendance / Rewards / Admin) instead of 00's "two destinations plus search". The shell comment records why (an admin console cannot fit two destinations). The taste is amended here rather than the product reverted: navigation is grouped by job, search-first, active = blue text no pill. |
| Landing (student door) | Holds | 05 s12 shipped option (2): Thai signpost, three steps, staff door as last quiet line, signed-in staff redirected to courses. Cosmetic drift only (arbitrary 52px height, hairline shadows) — token-clean, no hex. |
| Check-in arrival | Holds | Quiet moment promoted from prototype: bare number, class line, distance card, duplicate stays muted. Reload-restore via the you field (05 s9). |
| Student home / rewards / bag | Partial, debt named | Tabs shipped (sticky bottom bar) while 05 s11.5 argues for a quiet line instead — ratified as current pocket chrome; the line remains a future prototype, not built by assertion. 13px labels = debt (2.2). Near/affordable/received hierarchy and image slots comply (2.1, 2.5). |
| LivePill | Violated, fixed | animate-ping pulse contradicted 02 ("the Live row does not pulse; a pulse is decoration pretending to be information"). Pulse removed 2026-12-09; dot + word remain. |
| Uppercase classes on Thai headings | Dead CSS, harmless | theme.css :lang(th) forces text-transform none, so uppercase classes on Thai labels do nothing. Sweep them in the same pass as 2.2; do not churn files for this alone. |
| Radius on pocket cards | Pocket scale | rounded-2xl (16px) is used consistently across pocket cards, between staff lg/xl. Ratified as the pocket's card radius: same scale family, one step softer. Staff radius scale unchanged. |

Detector note: impeccable detect over web/src (37 files, regex rules) = 0 findings. Parsed-page rules (tiny text, contrast) did not run without a live page and remain an undercount; the contrast pairs in 01 s2 are the measured evidence for colour.

## 4. Open decisions (owner needed, in this order)

1. **Looped Thai: ship or drop.** 05 plans it for display lines only, scoped to the student route chunk. It has not shipped; system Thai (Thonburi/Leelawadee/Noto) carries the pocket today. Gate: Thai legibility evidence on the school's actual Windows laptops (04 open question 4). Until then, no-webfont stands.
2. **Tabs vs the quiet line.** Prototype the one-line navigation (05 s11.5) before building it. Tabs are the honest interim.
3. **Collection place and hours.** One config answer from the school (05 s10) upgrades every bag row from "ask at the office" to a place and a time.
4. **Pocket typography sweep.** 13px labels to 15px, dead uppercase classes removed, in one pass (2.2).

## 5. What would change this refinement

- Evidence that corridor Thai at 15px system type fails on school phones: promotes Looped Thai from planned to shipped, route-scoped.
- The quiet-line prototype winning: tabs retire from the pocket; chrome goes to zero as 05 intended.
- A student-first staff surface (for example students on classroom tablets): reopens the scale question for the desk room.
- Dark mode remains out; if ever in, the grays invert per 04 s1.12 and the pocket's white cards become the exception to re-derive, not carry over.

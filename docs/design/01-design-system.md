# 01 Design System

One token layer. Components consume tokens, never raw values. `tokens.css` in this folder is the reference implementation.

Direction: [00-taste-direction.md](00-taste-direction.md). Native Instrument.

## 1. Principles

| Principle | Consequence in the interface |
|---|---|
| Remove before you add | Every element on screen is asked what it would cost to delete. Two navigation destinations, not three. No density switch. |
| The exception is loud, the normal is quiet | Unmarked students hold ink. Checked-in students recede to grey. No colour does this work, only weight. |
| Numbers are evidence | W-codes, points, deltas, counters and timers are monospaced and tabular. Never proportional. |
| The platform draws the type | System font stack. Nothing downloads. Thai gets the OS Thai face, which is what Apple and Microsoft actually ship. |
| Motion is physics, not timing | Springs, interruptible, starting from the live on-screen value. Nothing has a fixed duration. |
| Chrome floats over content | Translucent materials with a scroll-edge fade. Not opaque bars eating a strip of the viewport. |
| Failure is designed, not defaulted | Every action has a stated failure state with a recovery step in the copy. |

## 2. Colour

Nine values. Two of them are hues. This is the whole palette.

### Neutrals

| Token | Value | Use |
|---|---|---|
| `--paper` | `#fbfbfd` | Page canvas |
| `--white` | `#ffffff` | Cards, sheets, QR quiet zone |
| `--subtle` | `#f5f5f7` | Grouped regions, table header, selected row |
| `--line` | `#e6e6eb` | The only border colour |
| `--muted` | `#86868b` | Secondary text, checked-in names, placeholders |
| `--body` | `#424245` | Body copy |
| `--ink` | `#1d1d1f` | Headings, unmarked roster names, primary button fill |

### The two hues

| Token | Value | Use | Never |
|---|---|---|---|
| `--blue` | `#0066cc` | Interactive only: active route, primary action, focus ring, the live dot | Decoration, charts, badges, anything that is not pressable or live |
| `--red` | `#d70015` | Destructive action and error | Absence. Absence is not an error |

Contrast, measured: `#1d1d1f` on `#fbfbfd` is 16.1:1. `#424245` on `#fbfbfd` is 9.6:1. `#86868b` on `#fbfbfd` is 3.6:1, so it is for 13px-and-up secondary text only, never body copy. `#ffffff` on `#0066cc` is 5.4:1. `#0066cc` on `#fbfbfd` is 5.2:1. `#d70015` on `#fbfbfd` is 5.6:1.

### Colour rules

1. **No colour encodes state.** Presence, absence, success, limits and warnings are a ring, a check, ink weight and words. A colour-blind teacher, a washed-out projector and a monochrome screenshot must all read identically.
2. **Blue means pressable or live.** If it is blue and it cannot be pressed, it is a bug.
3. **Red means stop.** Destructive action, error text, error border. Nothing else, ever.
4. **No gradients, no glass for decoration, no glow, no tinted shadows.** The only translucency in the product is functional chrome (section 6).
5. **One blue.** There is no second accent, no secondary brand hue, no category colours. If two things need distinguishing, they need different words or different positions.

## 3. Typography

The system's own faces. Zero bytes downloaded, and the Thai face is the one the OS vendor ships.

| Role | Stack |
|---|---|
| Display | `-apple-system, BlinkMacSystemFont, "SF Pro Display", "Segoe UI Variable Display", "Segoe UI", system-ui, sans-serif` |
| UI | `-apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI Variable Text", "Segoe UI", system-ui, sans-serif` |
| Numerals | `ui-monospace, "SF Mono", SFMono-Regular, Menlo, Consolas, monospace` |

What Thai resolves to, and why that is correct: Thonburi on Apple, Leelawadee UI on Windows, Noto Sans Thai on Android. Each is the face the platform uses for its own Thai interface, so the app matches the system it is running on rather than imposing a fifth voice. The trade is pixel-identical rendering across machines; the gain is that the product looks native everywhere and ships no font bytes.

### Scale

| Token | Size / line | Use |
|---|---|---|
| `--text-xs` | 11 / 15 | Caption, overline labels |
| `--text-sm` | 12 / 17 | Footnote, metadata |
| `--text-sub` | 13 / 19 | Subhead, secondary rows |
| `--text-base` | 15 / 22 | Body, table cells |
| `--text-md` | 17 / 22 | Emphasised body, sheet titles, roster names |
| `--text-lg` | 20 / 25 | Section headings |
| `--text-xl` | 24 / 28 | Page titles |
| `--text-2xl` | 32 / 36 | Room course name, student points moment |
| `--text-display` | 48 / 50 | The roster counter only ("11 / 18") |

Weights 400, 500, 590, 700. Tracking is size-specific, which is the part most implementations get wrong: `-0.03em` at display, `-0.02em` at title, `-0.01em` at heading, `0` at body, `+0.01em` at caption. A single letter-spacing for all sizes is wrong at both ends.

### Thai typography rules

- Body leading 1.6, headings 1.3. Thai stacks vowels above and tone marks below the baseline.
- No italic. Browsers synthesise a slant that breaks the script. Use weight or colour for emphasis.
- No `text-transform`. Thai has no case.
- `word-break: normal; overflow-wrap: anywhere` only on long Latin identifiers. Never `break-all` on Thai.
- Thai and Latin in one string is normal (`Class Attendance 3`, `W240567`). Do not force a space around Latin runs.
- Dates: staff surfaces use `8 Aug 2026`. Student surfaces use `8 ส.ค. 2569` (Buddhist era, presentation only, the API stays Gregorian). Times are 24 hour on both.

### Numbers

Every numeric column, point value, W-code, countdown and ID uses the mono family with `font-variant-numeric: tabular-nums`. Right-align point columns. Signed values always carry the sign: `+10`, `-100`.

## 4. Space and layout

Four-pixel base, spent generously: 4, 8, 12, 16, 20, 24, 32, 40, 48, 64, 96. Page gutter 24px, 32px above 1024px. Content max 1120px on desk surfaces; the room screen is full bleed.

**There is one density, and it is set for the room.** The earlier plan offered Desk / Classroom / Pocket as a switch. It is gone, because a settings control that must be set before the tool works is a design failure wearing a feature's clothes. Instead:

- The room screen is designed at projection scale first: 17px roster names, a 48px counter, a QR that scales with `clamp(260px, 34vw, 480px)`.
- The desk inherits the same sizes with more room around them. A coordinator's screen is calm, not cramped. That is the better outcome anyway.
- Phone is a breakpoint, not a mode: single column, 16px gutters, 48px controls, primary action in the lower third.

| | Desktop (≥1024) | Tablet (768-1023) | Phone (<768) |
|---|---|---|---|
| Row height | 52 | 52 | 60 |
| Control height | 40 | 40 | 48 |
| Page gutter | 32 | 24 | 16 |
| Roster columns | ring, name, W-code, school, state, points, action | ring, name, W-code, state, points, action | ring, name, state, action |
| Room layout | QR left 5fr, roster right 4fr | stacked, QR first | stacked, counter, QR, roster |

Columns drop by need, not by a user preference. School and enrolment date are desk facts and disappear on a phone.

## 5. Shape and elevation

| Token | Value | Use |
|---|---|---|
| `--radius-sm` | 6px | Inputs, small chips |
| `--radius-md` | 10px | Buttons, rows |
| `--radius-lg` | 14px | Panels, cards, sheets |
| `--radius-xl` | 20px | The QR frame, dialogs |
| `--radius-pill` | 980px | Status chips only |

One documented exception: the QR image is 0 radius, because rounded modules reduce scan reliability at distance. Apple's continuous corner curvature (the squircle) cannot be reproduced with `border-radius`; these generous radii approximate the feel and the doc says so rather than pretending otherwise.

**Depth comes from material and space, not from shadows.** Cards carry no shadow: a white surface on a `#fbfbfd` canvas plus a hairline is enough separation. Shadows exist only where something genuinely floats: the top bar over scrolling content, a popover, a sheet. Shadows are `0 8px 24px rgba(0,0,0,.08)`, never pure black, never tinted.

## 6. Materials

Chrome is a layer over content, not a strip above it.

- The top bar is `rgba(251,251,253,.72)` with `saturate(180%) blur(20px)`. Content scrolls underneath it.
- Sheets use `rgba(255,255,255,.86)` with the same blur. Never a light material on another light material.
- Where content meets floating chrome, a scroll-edge gradient fade replaces the 1px border.
- The top edge of a material carries a 1px `rgba(255,255,255,.6)` highlight, which is light catching the surface. This is what makes it read as material rather than a translucent div.
- Under `prefers-reduced-transparency`, every material becomes solid white with no blur. Under `prefers-contrast: more`, the border strengthens to `#b9b9c0`.

## 7. Motion

Springs. Nothing in the product has a fixed animation duration, because a duration is a guess about how far something travels and a spring is not.

| Token | Damping | Response | Use |
|---|---|---|---|
| `--spring-ui` | 1.0 | 0.30s | Anything that moves on its own: hover, focus, a row settling, a counter tick |
| `--spring-sheet` | 0.85 | 0.35s | Sheets and dialogs, which the user can catch mid-flight |
| `--spring-momentum` | 0.80 | 0.35s | Only where a gesture carried velocity |

Rules:

- **Feedback starts on pointer-down.** A button darkens the instant it is pressed, not on release.
- **Damping 1.0 by default.** No overshoot on a menu that simply appeared. Bounce belongs only to momentum.
- **Interruptible.** A sheet grabbed mid-flight follows the finger from its current on-screen position, not from its target. Never lock input during a transition.
- **Animate `transform` and `opacity` only.**
- **The one continuous animation** is the QR rotation progress. Under `prefers-reduced-motion` it becomes a static text line, `New code in 0:42`.
- **No entrance choreography, no scroll effects, no infinite decorative loops.** The scan landing is the only moment with any flourish, and it is 240ms.

## 8. Iconography

One family, 1.5px stroke at 20px, from SF Symbols on Apple and Phosphor elsewhere (the same glyph vocabulary, drawn to match the platform). Eleven glyphs: chevron-right, chevron-down, check, plus, minus, refresh, search, close, arrow-up-right, qr, warning. No hand-drawn paths.

Icon-only controls are allowed only for search and close inside dense rows, always with an accessible name. Every primary action carries a word.

## 9. Component inventory

| Component | States | Notes |
|---|---|---|
| Button | primary (ink fill), secondary (border), quiet (text), danger | 40 / 48. Label never wraps. Presses with a 0.97 scale on pointer-down |
| IconButton | rest, hover, focus, disabled | 44px hit area minimum |
| Field | rest, focus, invalid, disabled, helper, suffix | Label above, error below, no placeholder-as-label |
| Stepper | rest, min, max, invalid | Points award. Shows the resulting balance live |
| Combobox | idle, typing, loading, empty, results | Student and course search by W-code, name, nickname |
| PresenceMark | not-in, in, settling | 20px ring, filled check. Display only, never tappable. See `02-ui-taste.md` |
| Status | live, waiting, done, error | Dot plus text. Dot only when the state is genuinely live |
| CounterChip | neutral, attention | "11 / 18 in", "2 awards" |
| Table | loading, empty, error, full, sorted, selected | Sticky header, space between groups, no zebra |
| Sheet | closed, open, busy, error | Material surface, spring in, grabbable, drag to dismiss |
| Dialog | closed, open, confirm, busy | Destructive confirm only |
| Toast | success, failure | Outcomes only, and only for actions with no row to settle. Errors needing a decision stay inline |
| EmptyState | with action, without action | Operational instruction, no illustration |
| ErrorState | retryable, terminal | Always names what failed and what to do |
| Skeleton | row, panel, card | Shape-matched to the real content |
| QRPanel | rotating, expiring, expired, paused | Owns the rotation, the fallback code and the resume affordance |
| RoomHeader | live, offline, read-only | Material bar. Course, class, connection, close |
| StudentRow | not-in, in, awarding, awarded, ineligible | Ring, name, W-code, state, points, action |
| RedemptionRow | awaiting, delivered, rejected, selected | Age in the row, not a tooltip |
| LedgerRow | award, spend, correction | Correction pairs are visually linked |
| StatStrip | 2 to 5 stats, loading, empty | No cards, space between, hairline only at the group edge |
| ConnectionStatus | live, reconnecting, offline | Text plus dot. Offline is a persistent banner, not a toast |

## 10. Implementation notes

- Tokens ship as CSS custom properties. No Tailwind, no UI kit: the surface is about twenty components and the tokens are the system.
- No webfonts. No `@font-face`. If Thai legibility on the school's Windows laptops proves poor, one exception is documented in `00-taste-direction.md`.
- One breakpoint set: 768 and 1024. No `data-density`. `data-theme` is reserved for a future dark mode, which is not in this plan.
- Numeric formatting, Thai date conversion and signed-point rendering live in one module (`shared/lib/format`), not in components.
- Sheets need a real spring for interruptibility. Use the Web Animations API with a sampled spring, or Motion if the team accepts one dependency. Do not fake a sheet with a CSS transition and then claim it is interruptible.
- Component CSS lives next to the component; only tokens and the reset are global.

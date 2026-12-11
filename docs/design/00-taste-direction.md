# 00 Taste Direction (locked)

**Native Instrument.** An operational tool that feels like it came with the device.

One line: the system's own type, one blue, no colour-coded states, springs instead of timers, translucent chrome, and one design instead of three.

This supersedes the earlier "Warm Instrument" direction. What changed is almost entirely subtraction: six hues became two, three densities became one, 180 KB of webfonts became zero, and timed transitions became springs. The thesis did not change. What it looks and feels like did.

## The five moves

1. **The system's own type, not a webfont.** `-apple-system` on Apple hardware resolves to SF Pro; Thai resolves to Thonburi, which is what Apple actually ships in Thai. Windows resolves to Segoe UI Variable and Leelawadee UI, Android to Roboto and Noto Sans Thai. Nothing downloads, every script gets a face drawn by the platform vendor, and the app inherits the user's text-size setting for free. This is what a native app does, and it is more Apple than shipping a typeface that imitates Apple.
2. **One blue, and no colour for state.** `#0066cc` marks interactive things: the active route, the primary action, focus, the live dot. Destructive and error are `#d70015`. That is the entire palette of hues. Absence, presence, success and limits are carried by a ring, a check, ink weight and words. Six hues down to two.
3. **A ring and a check instead of a coloured rail.** The leading edge of every roster row carries a 20px circle: an empty ring when the student has not arrived, a filled check when they have. This is Reminders and Mail, and it works at four metres, in monochrome, and for a colour-blind teacher under a projector.
4. **Springs, not durations.** Nothing in the product has a fixed animation length. Motion is a critically damped spring by default (no overshoot) and a slightly under-damped one only where a gesture carried momentum. Feedback starts on pointer-down. A sheet can be grabbed mid-flight and reversed. That interruptibility is the whole reason it feels native rather than animated.
5. **One design, three viewports.** The density switch is gone. It was a settings panel that made the operator configure the tool before using it, and it existed because the desk design was too tight. The answer is not a toggle, it is a design generous enough to work projected and calm enough to work at a desk. Phone, tablet and desktop are breakpoints, not modes.

## What Jobs would have cut, and we cut

| Cut | The reasoning |
|---|---|
| The density switch | Three choices is a failure of nerve. Design it once, well. |
| Amber and green | If you need a colour to say the student is missing, the typography has not done its job. |
| Hairline under every row | Lines are a substitute for space. Space groups better and reads calmer. |
| Plex, and 180 KB of fonts | The platform already has better type than we can ship, and it covers Thai. |
| Timed transitions | A duration is a guess about how far something travels. A spring is not. |
| Three nav destinations | Two, plus search. Navigation depth is a symptom of unclear structure. |
| The sessions screen as a required step | The course row opens its live session directly. The class list is a disclosure. |
| The absence report as a nav item | It belongs to a session, not to the app. |
| Toasts for outcomes | A row that settles and a counter that ticks is the feedback. |

## Motion and material, concretely

- **Feedback on pointer-down**, not release. A button darkens the instant it is pressed.
- **Springs:** damping 1.0 with response 0.3 for anything that moves on its own; damping 0.85 with response 0.35 for sheets, which the user can catch. Approximated in CSS with `cubic-bezier(0.32, 0.72, 0, 1)` where a spring library is not warranted.
- **Chrome is a material, not a bar.** The top bar and sheets are translucent with a saturate and blur pass, and content scrolls underneath them. Where content meets the chrome there is a scroll-edge fade, not a 1px border. Never a light translucent surface on another.
- **Squircle, approximated.** Apple's continuous corner curvature cannot be reproduced with `border-radius`. We use generous radii (10 / 14 / 20) and say so rather than pretend.
- **Reduced motion is not no motion.** It is a cross-fade in place of a slide, and a text timer in place of a draining bar.

## The one moment of delight

Every product gets one. This one is the scan landing. The circle fills, a check draws itself, the counter ticks up, and the row settles back. It takes 240ms, it happens without a toast, and a teacher who has done it forty times in a class still feels it. Everything else in the product is quiet on purpose so that this moment is legible.

## Rejected alternatives

| Direction | Why not |
|---|---|
| **Warm Instrument** (previous: warm stone, teal, amber rail, three densities, Plex) | Good, and too many knobs. Six hues where two do the work, a settings panel where a decision does, and webfonts where the platform is better. |
| **Literal apple.com** (the marketing site: 80px display type, full-bleed product photography, pill CTAs) | That is a brochure language. An app is not a launch page, and a school attendance tool borrowing keynote spacing would waste a projector. |
| **Neutral SaaS** (Inter, cool slate, cards, rounded 12px everywhere) | The default that makes this look like every internal tool, and Inter has no Thai so a second family is forced anyway. |
| **Dark ops / terminal** | Dies on a lit projector and clashes with LINE's white webview. |
| **Playful consumer** (illustration, emoji, confetti on scan) | Confetti on the eighteenth scan of a class insults the teacher. |

## What would change the direction

- **If the tool ever becomes student-first**, the phone view's warmth and larger type should be promoted to the whole product, and a Looped Thai face becomes defensible for the first time. **Triggered 2026-12-09** — see [06-taste-refinement-student-first.md](06-taste-refinement-student-first.md), which promotes warmth and scale to the student room only and records the audit.
- **If Thai legibility on the school's actual Windows laptops proves poor**, we ship one webfont (Noto Sans Thai) for the Thai run only, and nothing else. The system stack stays.
- **If the QR stops being the central object**, the product loses its one loud thing and the composition needs rethinking, not retuning.
- **If dark mode is required for evening classes**, the grays invert cleanly and the blue holds. Nothing else in the system moves.

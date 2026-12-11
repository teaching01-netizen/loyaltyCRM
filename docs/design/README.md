# Check-in and Rewards: Design Plan

Source material: `warwick-admin-feature-map.md`, `warwick-data-model-and-operations.md`, `warwick-web-client-feature-map.md` (project root). Every decision below is grounded in what those three documents observed on the live system. Where a decision depends on data the documents do not show, it says so and the item is marked as gated.

## The read

Reading this as: an operational instrument for Thai school staff and students, used standing up in a classroom and sitting at a back-office desk, with a native, restrained language, leaning toward the platform's own type and a hand-built token layer rather than a UI kit.

**Taste direction: Native Instrument.** The system's own type, one blue, no colour-coded states, springs instead of timers, translucent chrome, and one design instead of three. Locked in [00-taste-direction.md](00-taste-direction.md), which also records the four directions rejected and why.

This is not a landing page. The taste disciplines apply (one accent, one radius scale, no em-dash, no AI tells, full loading and empty and error states, contrast checked). The landing-page composition rules do not apply (hero stacks, scroll choreography, bento rhythm, eyebrow counts). An instrument earns trust by being predictable, not by being surprising.

## The thesis, in three lines

1. **The exception is loud, the normal is quiet, and neither uses colour.** A roster is a list of people you still need. Unmarked students hold ink; checked-in students recede. A ring and a check carry it.
2. **The QR is the hero.** It is the only object in the product allowed to be large, saturated and centred. Everything else is a working surface around it.
3. **One design, three viewports.** Phone, tablet and desktop are breakpoints, not modes. There is no density switch to configure before the tool works.

## The documents

| File | What it settles |
|---|---|
| [00-taste-direction.md](00-taste-direction.md) | The direction, the five moves, what was cut, what would change it |
| [01-design-system.md](01-design-system.md) | Colour, type, space, shape, materials, motion, icons, component inventory |
| [02-ui-taste.md](02-ui-taste.md) | Screen recipes and the banned list. What good looks like, surface by surface |
| [03-ux-taste.md](03-ux-taste.md) | Flows, state machines, timing budgets, failure matrix, bilingual copy, accessibility |
| [04-designer-decisions.md](04-designer-decisions.md) | The gaps the source docs expose and the design answer to each, plus the Apple pass, scope, metrics, QA, handoff |
| [05-student-surface.md](05-student-surface.md) | The student surface: the Pocket, its three moments, its doors |
| [06-taste-refinement-student-first.md](06-taste-refinement-student-first.md) | 2026-12-09 refinement: student-promoted Native Instrument, whole-app audit, named debt |
| [07-asset-art-direction.md](07-asset-art-direction.md) | Imagery: energy budget, reward-photo and icon families, asset manifest, exceptions |
| [tokens.css](tokens.css) | The token layer as real CSS, ready to drop in |
| [../architecture/](../architecture/README.md) | How this becomes a running system: React, Go, PostgreSQL |

## One assumption to confirm

These documents were first written assuming the Warwick admin console stays the system of record. The architecture plan builds a Go service and a PostgreSQL database, which means **this system owns the data**. That flips four decisions: the student surface is ours at `/checkin/:token` rather than a LINE web client, staff may add a check-in with a note, `checked_in_at` is real and shown in the absence view, and multiple staff sessions per account are allowed. Section 1 of [04-designer-decisions.md](04-designer-decisions.md) records each with its reasoning.

## Non-negotiables

- No colour outside the token file. No state conveyed by colour at all.
- The QR code itself is never rounded, never tinted, never placed on a gradient, and always has a white quiet zone of at least four modules.
- Point values, W-codes and timers are always monospaced with tabular figures.
- Thai text never receives italic, uppercase, or letter-spacing. Thai body leading is 1.6.
- Every list has four states designed: loading, empty, error, full.
- A dead QR is never left on screen without an explanation and a way back.
- No webfont. The platform draws the type, including Thai.
- Nothing in the interface has a fixed animation duration.

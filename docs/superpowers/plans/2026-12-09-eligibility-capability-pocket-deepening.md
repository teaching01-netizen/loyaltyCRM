# Eligibility · Capability · Student Pocket Deepening — Implementation Plan

**Goal:** Three deepenings in dependency order — (1) one Eligibility module owning counts+decision so roster and award cannot disagree, (2) one Capability module owning issue/resolve/renew/revoke so token→Student resolution exists once, (3) one Student pocket data provider owning mount, Balance, affordability, and gates so pocket surfaces stop assembling the surface by hand.

**Decisions (grilled 2026-12-09, confirmed):**
- C1: Campaign limit judged **per Session** for class awards; global only for campaign awards (Give Points). Correction does **not** reopen Eligibility. Eligibility module owns counts + decision; Ledger keeps Balance lock + transaction. SessionIsOpen flag and dead PointsAwardedInSession deleted. Server-only (client display-max in room.tsx stays; revisit under wire Candidate). Agreement test retargeted at module against real Postgres; no fake count store.
- C2: One Resolve → Resolved{Student, kind, open Session for scan}; login renewal inside Resolve, scan never renews. Renewal threshold defined once; two-phase shape kept (in-memory gate avoids DB hit, SQL guard authoritative). Clock via constructor. Whole lifecycle in Capability module; pocket reads consume Resolved separately. View-type cleanup deferred to wire Candidate.
- C3: Provider mounted once per pocket page, keyed by Capability kind ({kind:'login'} | {kind:'scan', token}); StudentSurface config deleted. Module owns single Balance (precedence inside). Live-Balance affordability rule in module (pending spends count as redeemed; server insufficient_point flag not used for nearest). Module owns single pending/error gate (copy + retry, never blank). Scan restore/identify/checked-in state inside module. Shared mountPocket test harness.

**Sequence:** Phase 1 → Phase 2 → Phase 3. Phase 1 is independent. Phase 3 keys off the Capability kind language Phase 2 freezes (backend kinds already exist; frontend kind union mirrors them).

**Vocabulary:** module, interface, implementation, depth, seam, adapter, leverage, locality. Domain: Student, Session (class), Campaign, Ledger entry, Correction, Balance, Student pocket, Capability, Catalogue, Bag, Eligibility.

**Global verification (every phase):**
- [ ] `go vet ./...` clean; `go test ./internal/domain/ ./internal/qr/ ./internal/realtime/ ./internal/xlsx/` green without DB
- [ ] `TEST_DATABASE_URL=... go test ./internal/service/ ./internal/httpapi/` green (DB suites skip without it — never merge on skips alone)
- [ ] Web phases: `cd web && npm run typecheck && npm test`
- [ ] No wire shape changes except where a task says so explicitly

---

## Phase 1 — Eligibility module (Candidate 1)

**Before:** Pure rules in `internal/domain/rules.go` (`AwardEligibility`, `EvaluateAward`, `withinCaps`) judge counts assembled by callers. Three count definitions: roster SQL global campaign count (`internal/store/attendance.go:51-56` lateral, `campaign_id` only), Ledger per-Session count (`AwardsFromCampaignInSession`, `attendance.go:207`) duplicated in AwardClass/AwardScan blocks (`ledger.go:186-207`, `264-286`), dead `PointsAwardedInSession` (`attendance.go:179`, 0 callers). Requests carry redundant `SessionIsOpen` beside `Session.Status` (`rules.go:17,38` vs `entities.go:203` `Session.IsOpen()`).
**After:** `internal/service/eligibility.go` owns both count queries and both decisions. Roster read and award writes ask it the same question. Pure domain rules remain, called from inside the module; `SessionIsOpen` deleted from both request structs.

### Task 1.1 — Specify the Eligibility module interface (no behavior change)

- [x] 1.1.1 Define module surface in `internal/service/eligibility.go`:
  - `CountsForClassAward(ctx, q, sessionID, studentID) → (thisSessionPoints int32, fromCampaignInSession int32, err)` — wraps `Points.AwardsInSessionFor` + `Attendance.AwardsFromCampaignInSession`; q is `store.Querier` so award path passes its tx, read path passes pool.
  - `DecideClassAward(session domain.Session, thisSessionPoints, fromCampaignInSession, points int32) domain.AwardDecision` — derives open from `session.IsOpen()`, delegates to `domain.EvaluateAward`/`AwardEligibility` semantics (points==0/counts-only variant for roster: roster asks with points=1 equivalent per current `AwardEligibility`).
  - `CountForCampaignAward(ctx, q, campaignID, studentID) → int32` — wraps global `Attendance.AwardsFromCampaign`.
  - `DecideCampaignAward(campaign, already) → domain.AwardDecision` — wraps `domain.EvaluateCampaignAward`.
  - Document on module: Correction rows never reduce counts (predicate `corrects_entry_id is null` kept in both count queries — decision C1.2); class-award campaign count is per-Session (decision C1.1); campaign-award count is global.
- [x] 1.1.2 Constructor takes the two store modules it already wraps today (`store.NewAttendance(pool)`, `store.NewPoints(pool)`) — no new store types in this phase.
- **Dependencies:** none. **Failure:** none (additive).
- **Verification:** `go vet` passes; module compiles unused (temporarily) or is wired in Task 1.3 same-commit — do not leave unused exported API across commits; land 1.1+1.2 together.

### Task 1.2 — Fix roster count scope + route roster through module decision

- [x] 1.2.1 Roster SQL (`internal/store/attendance.go` Roster query, campaign lateral ~l.51): add `and l.session_id = sess.id` so `awarded_from_campaign` counts per-Session for class context. Keep `corrects_entry_id is null`.
  - Upstream: `domain.RosterEntry.AwardedFromCampaign` (`entities.go:217`) feeds `withEligibility`.
  - Downstream: wire `can_award` on roster rows — semantics change is the fix: a Student awarded in a previous Session of same Campaign becomes eligible again this Session.
- [x] 1.2.2 `withEligibility` (`internal/service/attendance_room.go:249-261`): replace direct `domain.AwardEligibility` call with Eligibility module's `DecideClassAward` (count-only mode). Delete `SessionIsOpen:` field set.
  - Failure case: roster for closed Session → decision SESSION_CLOSED → CanAward false (unchanged wire behavior).
- [x] 1.2.3 Delete `Attendance.PointsAwardedInSession` (`attendance.go:177-189`, verified 0 callers).
- **Dependencies:** 1.1. **Verification:** existing `TestRosterEligibilityFollowsTheCampaignLimit` passes; add per-Session case in Task 1.5.

### Task 1.3 — Route award writes through module (delete duplicated blocks)

- [x] 1.3.1 `Ledger.AwardClass` (`ledger.go:186-207`): keep session re-read in tx + `lockBalance` first (lock order unchanged — deadlock/race behavior preserved); replace the two count calls + `EvaluateAward` construction with `CountsForClassAward(ctx, tx, …)` + `DecideClassAward(session, counts, pts)`. Remove `SessionIsOpen:` from request (Task 1.4).
- [x] 1.3.2 `Ledger.AwardScan` (`ledger.go:~264-286`): same replacement. Confirm both blocks now identical in shape — if residual duplication remains, extract inside Ledger file, not a new abstraction.
- [x] 1.3.3 `Ledger.awardCampaign` (`ledger.go:~379`): replace `AwardsFromCampaign` + `EvaluateCampaignAward` with `CountForCampaignAward` + `DecideCampaignAward`. Global semantics unchanged.
- [x] 1.3.4 Wiring: construct Eligibility module wherever Ledger/Attendance modules are constructed (`cmd/api/main.go` wiring + service constructors that build `store.NewX(db.Pool())` today); thread into Ledger + Room receivers. No behavior change expected.
- **Failure cases:** tx vs pool q misuse (module must use passed q for all counts — award path counts must read inside lock tx; test in 1.5 race suite covers); NotFound mapping unchanged (`errs.NotFound("class")` still from session re-read).
- **Verification:** `award_race_test.go` + `ledger_test.go` green under TEST_DATABASE_URL; exactly-one-success under cap still holds.

### Task 1.4 — Delete SessionIsOpen from domain requests

- [x] 1.4.1 `domain/rules.go`: remove `SessionIsOpen` from `AwardRequest` and `EligibilityRequest`; inside `AwardEligibility`/`EvaluateAward` derive `req.Session.IsOpen()`. Closed-detail sentence unchanged.
- [x] 1.4.2 Update all constructors: `ledger.go` (after 1.3, none remain), `attendance_room.go withEligibility`, `domain/rules_test.go` agreement test, any test fixtures building requests.
- [x] 1.4.3 Edge: zero-value `Session{}` has Status != live → closed decision. Confirm no caller relied on flag=true with closed Status (that contradiction was the bug).
- **Verification:** `go test ./internal/domain/` green incl. agreement test.

### Task 1.5 — Retarget tests at the module

- [x] 1.5.1 `eligibility_test.go`: keep DB agreement property but assert through Eligibility module directly — roster decision (DecideClassAward count-only on roster counts) equals award decision (Counts+Decide in tx) for same Student/Session, incl. limit-1 Campaign.
- [x] 1.5.2 Add per-Session semantics case: Student awarded Campaign limit in Session A remains eligible in Session B (same Campaign); exhausted within Session A blocks second class award in A. (`TestClassAwardCampaignLimitIsPerClass` in `parity_test.go:139` already encodes award side — keep, point it at module where it currently calls Ledger directly only if natural; do not rewrite seeding.)
- [x] 1.5.3 Add Correction case: award → Correct → counts unchanged, second award still ALREADY_AWARDED, Balance reduced. (Proves decision C1.2.)
- [x] 1.5.4 `rules_test.go`: keep pure agreement test as implementation-detail test inside domain (cheap); update constructions per 1.4.
- **Verification:** full service DB suite green; `go test ./internal/domain/` green.

### Task 1.6 — Phase 1 acceptance

- [x] Grep: `SessionIsOpen` zero hits in internal/ (except maybe comments — remove stale comments in rules.go re requests); `PointsAwardedInSession` zero hits; roster SQL contains session filter.
- [x] Manual: room stepper for limit-1 Campaign Student after award in same Session disabled; next Session enabled. Award refusal sentence matches roster (`closedDetail`/cap sentences unchanged).

---

## Phase 2 — Capability module (Candidate 2)

**Before:** `internal/service/student.go` (582 lines, 12 methods, 11 fields): Login (`76`), Identify (`281`), Authenticate (`384`), Renew (`408`, 0 prod callers), RenewDue (`421`, threshold `now+idle-1h` duplicated with SQL in `store.Renew` which recomputes threshold from params), SignOut (`432`), newSession (`352`), accountExpired (`346`) + inline copies in `attendance_checkin.go:108-112`. Token→open-Session resolution implemented ×4: Identify, Me (`511`), CheckIn.sessionForScan (`attendance_checkin.go:81`), CheckIn.Info (`255`). Middleware `requireStudent` (`httpapi/student.go:60-86`) re-checks kind before RenewDue. Clock is a field (`now: time.Now` in ctor) overwritten directly by tests.
**After:** `internal/service/capability.go` owns issue/resolve/renew/revoke for both kinds. `Student` keeps pocket operations (Home, CourseDetail, Rewards, Redeem, Cancel, Me) consuming Resolved. One refreshAfter field; clock constructor-injected.

### Task 2.1 — Specify Capability interface + Resolved type

- [x] 2.1.1 Types in `capability.go`:
  - `Credential{ Kind string; Token string }` — login: cookie value; scan: raw QR token string from path/form.
  - `Resolved{ Student domain.Student; Kind string; Session *domain.Session; RenewedExpiry *time.Time }` — Session non-nil only for scan kind when token valid against open Session; RenewedExpiry non-nil only when login renewal fired during Resolve.
  - Errors reuse existing `errs` vocabulary (`InvalidToken`, `SessionClosed`, `Terminated`, `AccountExpired`, `Unauthenticated` as today) — no new codes (wire unchanged this phase).
- [x] 2.1.2 Operations:
  - `IssueLogin(ctx, wcode, phone, ip, ua) (Identified, error)` — current `Student.Login` body incl. limiter + one-message failure policy.
  - `IssueScan(ctx, qrToken, wcode, ip, ua, reuseToken) (Identified, error)` — current `Student.Identify` body.
  - `Resolve(ctx, cred Credential) (Resolved, error)` — scan: verify QR token + current rotation + open Session (2.3), load Student, allowed-in gate; login: hash lookup (`store.StudentSessions.Resolve` today via Authenticate), allowed-in gate, renewal two-phase (2.2). Scan never renews.
  - `SignOut(ctx, anyKindToken) error` — current `Student.SignOut` body.
- [x] 2.1.3 Constructor: `NewCapability(db, gen *qr.Generator, rotations RotationReader, scanTTL, loginIdle, loginMax, refreshAfter time.Duration, now func() time.Time)` — production passes `time.Now`; tests pass fake clock. `refreshAfter` replaces both literal `time.Hour` sites (`student.go:412,425,428`).
- **Dependencies:** Phase 1 independent; land after 1.3 wiring patterns known. **Verification:** compiles; no callers yet (land with 2.2/2.3).

### Task 2.2 — Renewal: one threshold, two-phase kept

- [x] 2.2.1 Move gate logic: module helper `renewalThreshold(now) = now.Add(loginIdle - refreshAfter)` — single definition used by gate.
- [x] 2.2.2 Resolve (login): if session row from lookup is before threshold → call `sessions.Renew(ctx, hash, now, loginIdle, refreshAfter)` (existing SQL guard unchanged: absolute expiry, `expires_at < absolute_expires_at`, threshold param $5 derived from same fields); on renewed=true set `Resolved.RenewedExpiry`.
- [x] 2.2.3 If gate not due → zero DB writes (hot path preserved for Home polling).
- [x] 2.2.4 Delete `Student.Renew` and `Student.RenewDue` after callers move (middleware in 2.4; grep confirms Renew 0 prod callers today).
- **Failure:** renewal error during Resolve — today middleware ignores renew error (`rerr == nil && renewed`) and serves request. Preserve: Resolve returns Resolved with RenewedExpiry nil on renew error (log inside module), does not fail request. Document decision in code comment.
- **Verification:** session tests: due-renew extends + cookie expiry returned; not-due performs no UPDATE (assert via fake clock + expiry unchanged in DB); scan Resolve never extends.

### Task 2.3 — Scan resolution + rotation read extraction

- [x] 2.3.1 Extract current-rotation read (today raw SQL in `attendance_room.go` `currentRotation` on `db.Pool()`) into `store.Attendance.CurrentRotation(ctx, sessionID)` — read-only move, no SQL change. Room write paths keep using existing helpers this phase (deps-bag candidate deferred) but must not duplicate the read SQL after move.
- [x] 2.3.2 `RotationReader` interface (internal seam, one prod adapter = store.Attendance method value): `CurrentRotation(ctx, sessionID) (string/current rotation type, error)` matching `qr.CheckRotation` needs.
- [x] 2.3.3 Resolve(scan): `qr` verify token → load Session by `tok.SessionID` (NotFound → `InvalidToken`, as `sessionForScan` today) → `session.IsOpen()` else `SessionClosed` → rotation check → load Student by tok student → allowed-in gate (2.5) → Resolved{Session: &session}.
- [x] 2.3.4 `CheckIn.sessionForScan` (`attendance_checkin.go:81-102`) deleted; `ByToken`/`ForStudent` (`35,65`) reworked to call `Resolve` then proceed to enrollment + record logic in `forScan`. `CheckIn.Info` (`255`) consumes Resolve(scan) for Session+student display fields; delete never-populated `Student map[string]any` field (`:250`) only if wire test confirms unused — else leave and note (check first).
- **Dependencies:** 2.1, 2.3.1 before 2.3.3. **Failure:** wrong/rotated-out token → same errors as today (`qr.CheckRotation` error passthrough); closed Session → `SessionClosed` before rotation check (order preserved from sessionForScan).
- **Verification:** `student_session_test.go` scan cases green; manual: expired QR → invalid token copy unchanged; closed room QR → closed copy unchanged.

### Task 2.4 — Middleware consumes Resolved; doors rewired

- [x] 2.4.1 `requireStudent` (`httpapi/student.go:60-86`): replace Authenticate+kind-check+RenewDue with `capability.Resolve(login cred)`; if `RenewedExpiry != nil` → `setStudentCookie` as today; context value carries Student as today (handlers unchanged this phase).
- [x] 2.4.2 Login door handler → `capability.IssueLogin`; scan identify door → `capability.IssueScan`; sign-out → `capability.SignOut`. Response shapes unchanged.
- [x] 2.4.3 `Student.Me` (`student.go:511`): stop re-verifying token — signature becomes pocket read over Resolved/Student + month; httpapi Me handler passes resolved Student from context + month param only. (Wire: token-in-path for scan me endpoint `GET /checkin/{token}/me` — handler resolves scan cred via Capability.Resolve then calls pocket Me; response shape unchanged.)
- [x] 2.4.4 Delete dead token param: `Student.Rewards(ctx, _ string, student)` (`student.go:449`) → `Rewards(ctx, student)`; fix both httpapi callers (`student.go:130` path token, `:240` "").
- [x] 2.4.5 Wiring: `cmd/api/main.go` constructs Capability (pass `refreshAfter = time.Hour` at wiring site beside durations l.106), passes into `httpapi.Deps`/`Server`; `Student` constructor loses qr/limiter/session-store deps (keep what pocket ops need: students, rewards, points, courses, db, ledger, audit as today).
- **Verification:** `routes_test.go` + cookie tests green; manual: login cookie re-issued only when renewal fires (check Set-Cookie presence), scan cookie never renewed.

### Task 2.5 — Allowed-in gate single implementation

- [x] 2.5.1 Move `accountExpired` + `IsActive` check into Capability Resolve (both kinds): terminated → `errs.Terminated()`; expired → `errs.AccountExpired()`. Login IssueLogin keeps its own pre-issue checks as today (one-message policy — do not change failure uniformity).
- [x] 2.5.2 Delete inline copy in `attendance_checkin.go:108-112` (`forScan`): Resolve has already refused; `forScan` keeps enrollment check (`IsEnrolled`) + record logic. Update `CheckIn.ForStudent/ByToken` signatures to accept Resolved where they currently take `domain.Student` — callers: scan door handler, login-door check-in path if any (grep `ForStudent` callers first).
- [x] 2.5.3 Grep gate duplicates after: `ExpiresAt.After` pattern appears only in Capability (plus admin-side student management, untouched).
- **Verification:** terminated/expired scan refusal copies unchanged; DB session tests cover both kinds.

### Task 2.6 — Split Student struct; delete dead fields

- [x] 2.6.1 `student.go` keeps: Home (`146`), CourseDetail (`210`), Rewards (`449`, post-2.4), Redeem (`465`), Cancel (`475`), Me (`511`, post-2.4). Remove moved methods. Delete unread `attendance *Attendance` field (`:29`, 0 reads — verify grep before delete).
- [x] 2.6.2 Constructor `NewStudent` signature shrinks accordingly; update `cmd/api/main.go:106` + test constructions.
- [x] 2.6.3 `asset` grep for leftover references: `RenewDue`, `.Renew(`, `Authenticate(` on Student — zero prod hits.
- **Verification:** `go vet ./...`; httpapi student handlers unchanged on wire.

### Task 2.7 — Tests retargeted at Capability interface

- [x] 2.7.1 `student_session_test.go`: construct via `NewCapability(...)` with fake clock adapter; delete direct field writes (`s.now`, `s.limiter.now` l.38-39) and `&Student{…}` literal (l.552). Limiter moves with module: fake clock injected into limiter at construction.
- [x] 2.7.2 Keep DB-backed cases (real Postgres) crossing Resolve/Issue interfaces: scan fixed 30m (no slide after use), login slides once per refreshAfter, absolute cap loginMax, terminated/expired refusals both kinds, SignOut revokes.
- [x] 2.7.3 Add RenewedExpiry assertion cases from 2.2 verification.
- **Verification:** `TEST_DATABASE_URL go test ./internal/service/ -run TestStudentSession` green; no test sets unexported fields of Capability/Student (grep `\.now =\|limiter.now =` in test = 0).

### Task 2.8 — Phase 2 acceptance

- [x] Grep: `RenewDue` 0 hits; `time.Hour` renewal literals only at wiring; token→Session resolution exists only in capability.go (plus qr verify/roster paths untouched).
- [x] Manual: scan login flow end-to-end (QR→identify→cookie→check-in refresh), login flow (W-code+phone→cookie→Home poll 20s with no DB renew writes until due).

---

## Phase 3 — Student pocket provider (Candidate 3, web)

**Before:** `web/src/shared/student-data.ts` (296 lines): `StudentSurface` 6-field config (`19-29`) assembled per caller; `useStudentData` returns 7 fields; mounted 2×/page (route `student-rewards.tsx:11` + panel `student-panels.tsx:62`; bag `375`; scan `checkin.tsx:152`+`346`+panels). Balance fallback chain `student-data.ts:83-84` + overrides `checkin.tsx:155,368` + Home direct read `student-home.tsx:144`. `nearestRewardOf` (`student-panels.tsx:44`) vs panel re-derivation (`93-106`). Gates duplicated route (`student-rewards.tsx:13-28`) + panel (`66-85`). Scan restore effect-mirror `checkin.tsx:49-63`.
**After:** `StudentPocketProvider` in `student-data.ts` (module keeps filename) mounted once per pocket page by router `PocketFrame` (login) / checkin route (scan). Panels consume context hook `useStudentPocket()`. Config type deleted.

### Task 3.1 — Provider skeleton + kind derivation

- [x] 3.1.1 Replace `StudentSurface` with internal derivation: provider props `{ kind: {type:'login'} | {type:'scan', token:string} }`. Derive inside: base (`/student` | `/checkin/{token}`), profilePath (`/student/bag` | `/checkin/{token}/me` — verify against current consts `student-bag.tsx:5`, `checkin.tsx:147-151`), signedIn (kind==login), keys via existing `qk` (`studentCatalogue(base)` etc. — keys unchanged, wire untouched).
- [x] 3.1.2 Move existing hook implementation (queries, scope `student:{base}`, optimistic capture/restore/applyBalance, mutations) into provider as internal state — behavior-preserving move first; consumption changes in 3.2.
- [x] 3.1.3 Home polling: provider holds homeWanted state; internal hook `useStudentHome()` (consumed only by Home page) registers interest on mount/unmount; home query `enabled: signedIn && homeWanted`, `refetchInterval: homeWanted ? 20_000 : false` (staleTime/refetchOnWindowFocus as today l.63-72). Delete `homePoll` surface flag + `HOME_SURFACE` in `student-home.tsx`.
- [x] 3.1.4 401/home-error redirect effect inside provider (once): login kind + home error → navigate `/student/login` replace (today `student-data.ts:77-81`).
- **Dependencies:** Phase 2 kind language frozen (backend scan/login semantics unchanged on wire — frontend-only phase, can technically start earlier; sequence kept for review size).
- **Verification:** typecheck passes with old callers still compiling via temporary adapter OR land 3.1+3.2 together — prefer together per route.

### Task 3.2 — Context consumption; panels and routes rewired

- [x] 3.2.1 Export `useStudentPocket()` context hook returning today's 7-field shape initially (catalogue, bag, home, balance, redeem, redeemReward, cancel) — narrowed in 3.3/3.4.
- [x] 3.2.2 `RewardsPanel`/`BagPanel` (`student-panels.tsx:62,375`): drop `surface` prop, consume context. Delete per-panel gate blocks (moved to 3.5 gate — coordinate order: land 3.5 same change or keep panel gates until 3.5; do not leave both).
- [x] 3.2.3 Routes `student-rewards.tsx`/`student-bag.tsx`: delete duplicated SURFACE consts + gate blocks; keep header (title + Balance pill — pill reads context balance in 3.3). `student-home.tsx:47`: consume `home` from context + register homeWanted (3.1.3); delete direct `home.data.student.balance` read (3.3).
- [x] 3.2.4 Router: `PocketFrame` (`router.tsx:145`) wraps children in `<StudentPocketProvider kind={{type:'login'}}>`; checkin route element wraps in scan provider in Task 3.6.
- [x] 3.2.5 Prefetch: `prefetchStudentHome/Catalogue/Bag` (`student-data.ts:238-259`) gain kind-derived base param or move inside provider as `warm()` exposed via context; `student.tsx` StudentTabs warm calls (`student.tsx:155-157`) updated to match. Bundle note: student.tsx imports from student-data today — keep import direction, no new cycle (provider in same module).
- **Verification:** `npm run typecheck`; manual double-mount gone (React devtools/profiler or temporary log count in mutation scope — remove log).

### Task 3.3 — Single Balance inside provider

- [x] 3.3.1 Provider state: `settleBalance: number | undefined` updated in mutation onSettled from server result (redeem/cancel/check-in) — precedence: settleBalance ?? catalogue.data?.balance ?? bag.data?.student.balance ?? home.data?.student.balance ?? identifyBalance (scan, 3.6) ?? 0. Expose as `balance` in context.
- [x] 3.3.2 `applyBalance` cache patching (3 shapes) stays internal implementation (today `student-data.ts:100-112`).
- [x] 3.3.3 Delete derivations: `checkin.tsx:155` shownBalance override, `checkin.tsx:368` result-based derivation (replaced by 3.6 lastResult), `student-home.tsx:144` direct read. Header pills + arrival card read provider balance.
- **Failure:** all snapshots pending → 0 (today's behavior; gate in 3.5 hides pill until ready on catalogue/bag pages — Home pill shows 0 briefly, unchanged).
- **Verification:** new test in 3.7 (catalogue error/pending → bag balance shown; after redeem settle → settle balance wins even before refetch).

### Task 3.4 — Affordability (nearest reward) inside provider

- [x] 3.4.1 Provider computes `nearestReward`: from catalogue.data?.rewards, candidates = not redeemed (exclude reward ids present in bag.data redemptions awaiting/delivered + optimistic pending redeem variables + optimistic bag entries), points > current balance (3.3, incl. settleBalance); pick min points (tie: server order). Expose via context.
- [x] 3.4.2 Delete `nearestRewardOf` export (`student-panels.tsx:44-59`) and panel re-derivation (`93-106`); arrival card (`checkin.tsx:373,413-416`) and RewardsPanel consume provider `nearestReward`. Server `insufficient_point` flag no longer consulted for this rule (field stays in types/wire untouched this phase).
- [x] 3.4.3 Edge: catalogue undefined (pending) → nearestReward undefined; gate (3.5) covers rendering.
- **Verification:** test 3.7 optimistic case: redeem cheapest affordable → nearest recomputes from patched balance without refetch; arrival card and grid agree.

### Task 3.5 — Single gate: pending/error owned by module

- [x] 3.5.1 Provider exposes `status: 'pending'|'error'|'ready'` derived from relevant queries per kind (login: catalogue-or-bag-or-home as page needs — simplest faithful rule: pending while any enabled query pending; error when catalogue or bag (scan) / bag (login rewards+bag pages) errors. Home page gate: home query. Document per-kind mapping in module comment; keep close to today's per-surface gates to avoid behavior surprises beyond blank→copy fix.)
- [x] 3.5.2 One gate renderer exported from module (e.g. `PocketGate` component): pending → existing skeleton/text shapes per page noun passed as prop `noun`; error → pocket-voiced copy (via `student-copy.ts` problem mapping) + Try again button calling `refetchAll` (provider invalidates its keys). Never returns blank.
- [x] 3.5.3 Delete gates: `student-rewards.tsx:13-28`, `student-bag.tsx:13-27`, panel gates `student-panels.tsx:66-85,377-396`. Pages wrap content in `PocketGate` once (headers inside ready branch so pill never shows placeholder balance).
- [x] 3.5.4 401 case: login-kind error from home query still redirects (3.1.4) instead of gate error — preserve precedence (redirect wins).
- **Verification:** test 3.7 gate-error case (stubFetch 500 → copy + retry visible; retry refetches); manual: offline reload of /student/rewards shows retry, not blank.

### Task 3.6 — Scan kind inside provider; checkin.tsx becomes renderer

- [x] 3.6.1 Provider scan internals: info query `GET /checkin/{token}` (CheckInInfo, today `checkin.tsx:40-45`), restored query `GET /checkin/{token}/me` (`qk.studentSession(token)`, 5m staleTime), identify mutation (W-code → identify → cookie/session), check-in mutation (POST scan). State exposed: `scanState: { student?: StudentIdentity; checkedIn: boolean; lastResult?: points result }` where checkedIn derives from bag profile `you.checked_in` when loaded else lastResult/identify response — single derivation in module.
- [x] 3.6.2 Delete in `checkin.tsx`: restored→effect→setStudent mirror (`49-63`), local `result` state (`343-362` area), Balance overrides (3.3.3), local surface consts (`147-155`). Page keeps: shell/brand framing, W-code form (calls provider identify), arrival card (reads provider balance + nearestReward + lastResult), panels (context consumers).
- [x] 3.6.3 Router: checkin route element wrapped in `<StudentPocketProvider kind={{type:'scan', token}}>` (token from route param — wrapper component reads `useParams`; PocketFrame pattern).
- [x] 3.6.4 `useStudentCourseDetail` (`student-data.ts:224`) unchanged (separate query hook; course page is login-only and does not need provider state beyond session — confirm no balance use there; if it reads balance, route through context balance).
- **Failure:** invalid/expired token → info error copy path unchanged (`This code doesn't work` screen stays page-level, driven by provider info error state exposed read-only).
- **Verification:** manual scan flow: fresh token → identify → check-in → arrival card points/balance/nearest; reload mid-session → restored without re-asking W-code.

### Task 3.7 — Shared test harness + retargeted tests

- [x] 3.7.1 Create `web/src/test/mount-pocket.tsx`: `mountPocket({kind, fetchStub, route?})` returning rendered tree with QueryClientProvider (fresh client per mount, retry off as today), MemoryRouter, StudentPocketProvider; reuses existing `fetch-stub.ts`. Route-aware variant for home (initial entry `/student`).
- [x] 3.7.2 Retarget: `student-data.test.tsx` (4 tests — redeem/cancel/rollback via provider context consumer), `student-panels.test.tsx` (5 — update gate-error assertions to copy+retry), `student-home.test.tsx` (8 — harness swap, delete inline providers), `student-course.test.tsx` (3 — harness swap). Delete duplicated inline harness code in each.
- [x] 3.7.3 New cases: (a) scan-kind mount: restore path (me returns student → no W-code prompt state), identify flow; (b) Balance precedence (3.3.3); (c) optimistic affordability (3.4); (d) gate error + retry (3.5.4); (e) home polling only while Home mounted (queries observable via stubFetch call count with fake timers — keep simple: assert refetchInterval behavior via rerender/unmount).
- [x] 3.7.4 Grep: `StudentSurface` 0 hits; `useStudentData` 0 hits outside module internals (renamed/replaced); `nearestRewardOf` 0 hits.
- **Verification:** `cd web && npm run typecheck && npm test` all green; bundle check `npm run build` passes (provider must not pull panels into shell chunk — provider lives in student-data.ts reachable only via lazy pocket routes; verify check-bundle output unchanged in spirit).

### Task 3.8 — Phase 3 acceptance

- [x] Manual matrix: login kind (home poll live class, redeem with Undo, cancel), scan kind (restore, identify, check-in arrival), error paths (catalogue 500 → retry; home 401 → login redirect).
- [x] Double-mount check: redeem double-tap guard effective with panels+header both consuming (single provider instance) — rapid double-click test in harness or manual.

---

## Cross-phase cleanup & follow-ups (explicitly out of scope here)

- [ ] Wire view types for pocket reads (Candidate 4) — store-row leaks (`[]store.StudentReward` etc.) untouched by design.
- [ ] Client display-max arithmetic in room.tsx AwardSheet — revisit with wire Candidate (roster `remaining`).
- [ ] `student.tsx` 25-export split, Session bucketing, room stream adapter, handler-layer dedupe, attendance deps bag — separate candidates, unchanged.
- [ ] `GLOSSARY.md` updated during grilling: Campaign per-Session scoping; Correction does not reopen Eligibility. (Done 2026-12-09 alongside this plan.)

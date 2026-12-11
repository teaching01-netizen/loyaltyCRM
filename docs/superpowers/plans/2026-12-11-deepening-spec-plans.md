# Deepening spec plans — six candidates (design-it-twice winners)

Date: 2026-12-11 · Source: architecture review (HTML report in TMPDIR) + 6 parallel design-it-twice sub-agents.
Vocabulary: module / interface / implementation / depth / deep / shallow / seam / adapter / leverage / locality.
Each spec below is the WINNER of three radical designs (minimize-interface / maximize-flexibility / optimize-for-common-caller), scored by depth, leverage, locality, and the deletion test.

## Recommended execution order

1. **C6 + C2 first (parallel-safe, small):** C6 touches points.go/student.go/main.go:119,122; C2 touches service/migration.go, legacy assertion, httpapi server field, main.go:129, 5 test sites. Only overlap is main.go at distant lines — merge trivial. C2 must precede C3 (shared interface, below).
2. **C4 next:** Capability prove operations; value-returning seam, tx-free.
3. **C1 after C4** (its RecordScan step assumes C4's prologue in attendance_checkin.go; steps 1-2,4 independent).
4. **C3 after C2:** httpapi consumer interfaces + fakes. Its migrationSvc IS C2's MigrationService — one interface, defined once in httpapi.
5. **C5 last:** wire uncloning after C3 handler renames settle; golden tests are step 0.

Effort sketch: C6 ~0.5d, C2 ~0.5d, C4 ~1-2d, C1 ~3-5d (27 InTx sites), C3 ~3-4d (20 interfaces + fakes + 4 test conversions), C5 ~2-3d (22 type deletions, one per commit).

---

## C1 — Ledger owns the Balance transaction seam (Strong, local-substitutable)

**Winner:** named Ledger operations (no god-`Apply`, no composable `Work`) + store-owned `Audited` seam for siblings + one deep `RecordScan` operation.

Final interface additions/changes:
```go
// service — Ledger: no pgx.Tx, no store.Querier, no TxRunner crosses this seam.
func (l *Ledger) RecordScan(ctx, cmd ScanCommand) (RecordedScan, error) // NEW atomic check-in+award
type ScanCommand struct { SessionID, CourseID int64; StudentID uuid.UUID; Source string; Rotation *int32 }
type RecordedScan struct { Already bool; Scan ScanResult }
// store — pgx.Tx confined to store implementation:
func (s *Store) InTx(ctx, fn func(Querier) error) error            // was func(pgx.Tx)
func (s *Store) Audited(ctx, fn func(q Querier) (*AuditSpec, error)) error
func WriteAudit(ctx, q Querier, a AuditSpec) error                 // gains uuid.Nil->nil normalisation
```
Seam decisions: `TxRunner` deleted from service; Ledger/Siblings hold private per-module consumer interfaces (`InTx(Querier)` / `Audited`+`Querier`); `note()` deleted (Ledger → WriteAudit specs; siblings → Audited closures, nil spec = commit unaudited preserving Manual/Undo paths); CheckIn gets its own injected EventPublisher (a.ledger.pub bypass deleted); publish-after-commit unchanged.
RecordScan order inside one tx: enrolment → check-in insert → already⇒commit → awardScanTx (skip/refuse⇒commit alone; hard error⇒rollback whole) → audit → commit.
Steps: (1) store InTx/WriteAudit/note param mechanical; (2) Ledger private txRunner + WriteAudit, delete note; (3) RecordScan + pub fix (AFTER C4 prologue); (4) siblings onto Audited smallest-first: points presets → rewards → attendance Manual/Undo → imports → admin_rewards → admin_students → admin_courses → admin_staff; (5) delete TxRunner, assert `grep pgx.Tx internal/service` = 0.
Tests: award_race/ledger/parity unchanged (signatures untouched; testLedger helper gains check-in repo arg). New: RecordScan atomicity (hard failure rolls back check-in; refusal commits alone; duplicate ⇒ Already, no 2nd Ledger entry), Audited atomicity extension. Balance lock layer NOT faked (row-lock ordering unprovable by fake) — race tests stay real Postgres.
Risks: Audited specs must be built from in-closure reads; RecordScan pulls check-in insert into Ledger behind one narrow private interface (bounded, stated). Non-goals: no Work framework, no god-Intent, no outbox, no Eligibility/lock/wire/schema changes.

## C2 — Collapse the Migration module (Strong, in-process)

**Winner:** delete facade; httpapi-owned consumer interface satisfied directly by Legacy.
```go
// internal/httpapi/server.go, beside AdminService:
type MigrationService interface { // 9 methods, verbatim Legacy signatures; SyncConfigured dropped (Jobs bool carries it)
  ExportBundle(...); StageBundle(...); ApplyBundle(...); StartSync(...); StartFullSync(...)
  GetSyncJob(...); ApplySync(...); Jobs(...); FullSyncConfigured() bool }
```
Server.migration + Deps.Migration retyped MigrationService; httpapi does NOT import legacy. DTOs + MigrationConfig struct stay in service (legacy imports service).
Config helpers: DELETE service copies (zero callers, migration.go:36-85); legacy private cfg* helpers become sole source.
Wiring: main.go:129 `Migration: legacy.New(db, service.MigrationConfig{...}, slog.Default())`; delete `var _ service.Backend` assertion in legacy.
Tests: unwrap 5 call sites (httpapi migration/csrf/fullsync tests, service migration_integration/e2e). No fakes exist.
Steps: add iface+retype → rewire main+tests → delete Backend/Migration/NewMigration+service helpers → legacy cleanup → build/vet/grep NewMigration=0.
Deletion test decisive: deleting facade loses one field + 10 delegations; deleting Legacy loses the behaviour — Legacy is the deep module.
Non-goals: no signature/JSON/route changes; no Legacy split; SyncConfigured NOT folded into Jobs.

## C3 — httpapi Server module ×3 (Strong, mock)

**Winner:** B's per-area consumer interfaces + C's ergonomics; delete Deps/New.
Final shape: ONE Server struct, exported fields, 20 narrow consumer interfaces defined in httpapi/server.go (authSvc 3, roomSvc 5, checkInSvc 5, absencesSvc 2, pointsSvc 7, rewardsSvc 5, catalogSvc 3, studentPocketSvc 5, capabilitySvc 5, ledgerWriter 5, adminCoursesSvc 11, adminStudentsSvc 4, adminRewardsSvc 2, adminStaffSvc 11, auditSvc 2, mediaSvc 2, importerSvc 5, migrationSvc 9 = C2's MigrationService, hubSvc 1, dbPinger 1) + compile-time `var _ x = (*service.X)(nil)` proofs. Delete Deps, New, qrGen, AdminService.
Service side: export Admin aggregates as fields (AdminCourses/AdminStudents/AdminRewards/AdminStaff) mirroring Attendance{Room,CheckIn,Absences}; facade methods KEEP for Importer + service tests (internal seam, follow-up).
First fakes (embedded-interface stubs): fakeAuth → convert csrf_refresh_test; fakeCapability(+fakeStudentPocket/fakeLedgerWriter) → convert student_csrf_test (two-Ledger construction dies); fakeMigration → convert migration_test + migration_fullsync_test. Converted tests need no TEST_DATABASE_URL; DB fidelity stays in service tests.
Invariant: Router() must never dereference services at mount (testRouter builds Config+Log only).
Sequenced: (1) delete qrGen; (2) export Admin aggregates; (3) add ifaces+retype fields, rename handler sites (s.admin.Enroll→s.AdminCourses.Enroll), keep Deps/New temporarily; (4) delete Deps/New, main.go one literal, test syntax; (5) fakes+conversions; (6) fakeMigration conversions.
Risks: fake drift (permission strings stay covered by routes_test; role mapping stays service-tested — state split in test comments). Non-goals: no DTO decoupling, no Importer/Admin facade changes, no mock framework.

## C4 — Capability owns scan proof for a Session (Worth exploring, local-substitutable)

**Winner:** A's core with C's doors — 3 entry points, 1 private implementation.
```go
type ScanProof struct { Token qr.Token; Session domain.Session; Student domain.Student }
func (c *Capability) ProveScan(ctx, token, wcode, ip string) (ScanProof, error)
func (c *Capability) ProveForSession(ctx, sessionID int64, studentID uuid.UUID) (ManualProof, error)
func (c *Capability) ProveScanForStudent(ctx, token string, student domain.Student) (ScanProof, error) // ResolveScan adapter for ForStudent/Class
```
ProveScan contract: verify QR → Session load/open → rotation (current-or-previous; NEW for IssueScan — behavior tightening, flag) → normalize/validate (malformed: FieldValidation, NO limiter spend) → limiter spends BEFORE Student load → load (NotFound→uniform NotEnrolled) → checkAllowed (any refusal ⇒ same NotEnrolled code+message) → enrolment snapshot → proof. Pre-load errors distinct (leak nothing); post-load single uniform refusal. Enrolment checked TWICE deliberately: snapshot here (mint-only IssueScan has no tx) + authoritative in-tx recheck in forScan (unenrol race). Capability takes NO Querier/tx ⇒ order-independent vs C1.
Manual decision: adopt FULL gate (terminated+expired, distinct staff errors STUDENT_TERMINATED/ACCOUNT_EXPIRED — staff door, no enumeration oracle; uniformity buys nothing there) + enrolment. Expired-passing was accidental omission. Remedy path: reactivate/extend expiry first.
Privacy restored: checkAllowed/accountExpired/AllowScanAttempt private again.
Tests survive: student_session suite, TestLoginCheckInRecordsItsSource, repro scan tests. New: divergence table (unknown/terminated/expired/unenrolled byte-identical NotEnrolled from both scan doors), rotation both-doors, Manual distinct codes + reactivated-passes, spend timing (bad QR/malformed spend nothing; 11th well-formed RateLimited even unknown), unenrol-between-prove-and-tx refusal.
Non-goals: no Capability split, no login window changes, no session-date-aware Manual expiry, no award in Manual.

## C5 — Unclone the wire shapes (Worth exploring, in-process)

**Winner:** Design C — per-type rule: clone with service twin → delete type + tag view; transform → keep slim adapter; wire-native envelope → keep tiny type.
Inventory (82 prod types): 40 clones (22 deletable = service/domain twins; 17 envelopes kept; 1 composite kept) + 42 transforms kept. Wire layer 1409 → ~1000 lines; wire_migration.go 162 → ~60.
Delete: qrResponse (QRPayload pre-tagged), 8 pre-tagged migration clones, roleResponse→domain.Role†, staffRow→StaffView, campaignResponse→domain.Campaign†, teacherRow, courseCampaignsResponse, bulkFailure→service.BulkFailure, sessionStateRow/classRow/homeAttendanceRow/homeNextRow/studentCourseProgressRow/studentCourseDetailSessionRow/checkInPoints (tag service views, wire field order).
† Domain-tag gate: grep every MarshalJSON reaching Campaign/Role (audit/hub payloads); if leak, keep wire type as documented exception. Student/Session/LedgerEntry/Course NEVER tagged wholesale.
Nested slimming: roomResponse.QR→service.QRPayload; syncJobResponse.Report→*service.SyncReportView; publicCheckInResponse.Points→*service.AwardedPoints; profileResponse.You→*service.SessionState.
Steps: (0) golden JSON tests pin current bytes incl. zero values FIRST (key test can't see omitempty drift); (1) pre-tagged twins + service-side nil→[] guarantees (Failures, OtherIDs); (2) untagged twins one type per commit (tags→retarget clientTypes entry→switch handler→delete); (3) domain twins audit-gated; (4) slim kept adapters; (5) verify goldens byte-identical.
Known traps preserved by keeping adapters: next_cursor null-not-omitted; per_class_points omitempty; ledger campaign_id omitted vs movement null; studentRow "" vs omitted; always-null checkInInfoResponse.student (do not "fix").
Non-goals: no generic page[T], no codegen, no TS changes (web/ untouched), no MarshalJSON on domain.

## C6 — One month window for Ledger entries (Worth exploring, in-process)

**Winner:** Design A shaped by C — Points module owns one operation.
```go
type MonthEntries struct { Entries []domain.LedgerEntry; Month string; Months []string }
func (p *Points) EntriesForMonth(ctx, studentID uuid.UUID, month string) (MonthEntries, error)
// student.go studentPoints interface becomes exactly this one operation.
```
Timezone truth: Points.loc+now only. main.go: hoist pointsSvc instance, pass to NewStudent (replace db.Points() at :122). Student.now kept (Home/Rewards) but leaves month logic. domain pure functions unchanged as implementation detail.
Load-bearing: EntriesForMonth returns pre-mapped errs (FieldValidation month / Internal); Me() must STOP wrapping entry errors in Internal (invalid month → 500 bug otherwise).
Tests: domain rules tests survive; new TestEntriesForMonthHostZoneIndependence (fake clock UTC-located 2026-01-31T23:30Z, loc Bangkok ⇒ month 2026-02, from 2026-01-31T17:00Z) + Me() fake-seam regression. Test constructor sites updated: student_session_test.go:37, student_csrf_test.go:64.
Non-goals: no MonthWindow domain type, no per-student timezone, no httpapi/store/config changes.

## Cross-cutting notes

- C2∩C3: one MigrationService interface (httpapi), defined by C2, consumed by C3's Server. Land C2 first.
- C4→C1: C4's ProveScan is tx-free values; C1's RecordScan consumes already-proven IDs. Land C4 first, then C1 step 3.
- C3∩C5: both touch httpapi handlers (call-site renames vs return types) — sequential, C3 first.
- Everything above preserves routes, permissions, JSON keys, and DB schema. No candidate needs a migration.
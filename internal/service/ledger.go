// The ledger write module: the one place a points_ledger row is appended.
//
// Every writer of points takes the balance lock here, then appends one signed
// entry, moves the cached balance, and writes its audit row in the same
// transaction. Callers pass intent only — a session id, a student, an amount
// where the amount is theirs to name — and never a transaction, a resolved
// session, or a balance. The campaign a session pays from is resolved inside
// the transaction, under the lock, so a class closing mid-award cannot slip
// past a stale struct read before the transaction began.
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/store"
)

// CheckinEvent is the one typed shape of a room check-in event. The four
// producers (class award, scan, manual, undo) fill disjoint fields; omitempty
// keeps each wire payload exactly what it was when they were maps.
type CheckinEvent struct {
	SessionID     int64      `json:"-"`
	StudentID     uuid.UUID  `json:"student_id"`
	WCode         string     `json:"wcode,omitempty"`
	FullName      string     `json:"full_name,omitempty"`
	CheckedInAt   *time.Time `json:"checked_in_at,omitempty"`
	Source        string     `json:"source,omitempty"`
	PointsAwarded *int32     `json:"points_awarded,omitempty"`
	AwardedBy     string     `json:"awarded_by,omitempty"`
	AddedBy       string     `json:"added_by,omitempty"`
	Note          string     `json:"note,omitempty"`
	RemovedBy     string     `json:"removed_by,omitempty"`
}

// EventPublisher is the seam the module publishes through after commit.
// Production fans out over the realtime Hub; tests record.
type EventPublisher interface {
	PublishCheckin(ev CheckinEvent)
}

// txRunner is the Ledger module's private transaction seam: it runs a
// function inside one transaction. The Ledger never reads outside a
// transaction, so no Querier crosses it.
type txRunner interface {
	InTx(ctx context.Context, fn func(store.Querier) error) error
}

// Consumer interfaces for the Ledger module: exactly the repository methods
// it calls, copied from the store repositories.
type ledgerPoints interface {
	AppendEntry(ctx context.Context, q store.Querier, e domain.LedgerEntry) (int64, error)
	AddToBalance(ctx context.Context, q store.Querier, studentID uuid.UUID, delta int32) (int32, error)
	EntryByID(ctx context.Context, q store.Querier, id int64) (domain.LedgerEntry, error)
	ExistsCorrectionForEntry(ctx context.Context, q store.Querier, entryID int64) (bool, error)
	EnrollmentAwardPaid(ctx context.Context, q store.Querier, studentID uuid.UUID, campaignID, courseID int64) (bool, error)
}

type ledgerAttendance interface {
	LockBalance(ctx context.Context, q store.Querier, studentID uuid.UUID) (int32, error)
	CampaignByID(ctx context.Context, q store.Querier, id int64) (domain.Campaign, error)
}

type ledgerCourses interface {
	CourseSessionsForAward(ctx context.Context, q store.Querier, sessionID int64) (domain.Session, error)
}

type ledgerRewards interface {
	RewardByIDTx(ctx context.Context, q store.Querier, id int64) (store.Reward, error)
	ActiveRedemptionExists(ctx context.Context, q store.Querier, studentID uuid.UUID, rewardID int64) (bool, error)
	RedemptionForStudent(ctx context.Context, q store.Querier, id int64, studentID uuid.UUID) (store.RedemptionRow, error)
	CreateRedemption(ctx context.Context, q store.Querier, studentID uuid.UUID, rewardID int64, points int32) (int64, error)
	SpendEntryID(ctx context.Context, q store.Querier, redemptionID int64) (int64, error)
	SetRedemptionStatus(ctx context.Context, q store.Querier, id int64, status domain.RedemptionStatus, reason string, actorID *uuid.UUID) error
}

type ledgerAdmin interface {
	CampaignCourseIDs(ctx context.Context, q store.Querier, campaignID int64) ([]int64, error)
}

type ledgerStudents interface {
	IsEnrolledQ(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (bool, error)
	StudentBlockedQ(ctx context.Context, q store.Querier, studentID uuid.UUID) (bool, error)
}

// ledgerCheckIns is the check-in insert RecordScan records a scan
// through: exactly the attendance repository method the scan door used.
type ledgerCheckIns interface {
	CheckIn(ctx context.Context, q store.Querier, sessionID int64, studentID uuid.UUID, source string, rotation *int16, actorID *uuid.UUID, note *string) (int64, bool, error)
	ShareSession(ctx context.Context, q store.Querier, sessionID int64) (store.SessionLock, error)
	CurrentRotationQ(ctx context.Context, q store.Querier, sessionID int64) (int16, error)
}

// ledgerScanRecorder is the Ledger's one narrow consumer interface for
// recording a scan: enrolment recheck plus check-in insert, the two
// attendance reads/writes the scan door ran inside its transaction.
type ledgerScanRecorder interface {
	IsEnrolledQ(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (bool, error)
	StudentBlockedQ(ctx context.Context, q store.Querier, studentID uuid.UUID) (bool, error)
	CheckIn(ctx context.Context, q store.Querier, sessionID int64, studentID uuid.UUID, source string, rotation *int16, actorID *uuid.UUID, note *string) (int64, bool, error)
	ShareSession(ctx context.Context, q store.Querier, sessionID int64) (store.SessionLock, error)
	CurrentRotationQ(ctx context.Context, q store.Querier, sessionID int64) (int16, error)
}

// scanRecorder adapts the students and attendance repositories to
// ledgerScanRecorder; neither repository alone carries both methods.
type scanRecorder struct {
	students ledgerStudents
	checkins ledgerCheckIns
}

func (r scanRecorder) IsEnrolledQ(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (bool, error) {
	return r.students.IsEnrolledQ(ctx, q, courseID, studentID)
}

func (r scanRecorder) StudentBlockedQ(ctx context.Context, q store.Querier, studentID uuid.UUID) (bool, error) {
	return r.students.StudentBlockedQ(ctx, q, studentID)
}

func (r scanRecorder) CheckIn(ctx context.Context, q store.Querier, sessionID int64, studentID uuid.UUID, source string, rotation *int16, actorID *uuid.UUID, note *string) (int64, bool, error) {
	return r.checkins.CheckIn(ctx, q, sessionID, studentID, source, rotation, actorID, note)
}

func (r scanRecorder) ShareSession(ctx context.Context, q store.Querier, sessionID int64) (store.SessionLock, error) {
	return r.checkins.ShareSession(ctx, q, sessionID)
}

func (r scanRecorder) CurrentRotationQ(ctx context.Context, q store.Querier, sessionID int64) (int16, error) {
	return r.checkins.CurrentRotationQ(ctx, q, sessionID)
}

type hubPublisher struct{ hub *realtime.Hub }

func (p hubPublisher) PublishCheckin(ev CheckinEvent) {
	p.hub.Publish(ev.SessionID, "checkin", ev)
}

// HubPublisher adapts the realtime Hub to the publisher seam. A nil Hub
// yields a nil publisher, and the module then publishes nothing.
func HubPublisher(hub *realtime.Hub) EventPublisher {
	if hub == nil {
		return nil
	}
	return hubPublisher{hub: hub}
}

// Result is what a successful write did. Points is the signed delta applied:
// negative for a spend or the reversal of a positive award.
type Result struct {
	EntryID         int64
	StudentID       uuid.UUID
	Points          int32
	Balance         int32
	Origin          domain.LedgerOrigin
	CampaignID      *int64
	CampaignName    string
	SessionID       *int64
	CourseID        *int64
	CorrectsEntryID *int64
	RewardID        *int64
	RedemptionID    *int64
}

// ScanOutcome names what a scan award did. Refusal and skip are outcomes, not
// errors: the check-in a scan records stands either way, and the teacher can
// award by hand.
type ScanOutcome string

const (
	ScanAwarded ScanOutcome = "awarded"
	ScanSkipped ScanOutcome = "skipped"
	ScanRefused ScanOutcome = "refused"
	ScanFailed  ScanOutcome = "failed"
)

// ScanResult is a scan award's outcome plus, when awarded, the write itself.
type ScanResult struct {
	Result
	Outcome ScanOutcome
	Code    string // the domain refusal code when Outcome is ScanRefused
}

// Ledger is the single writer of ledger entries and balances. It is safe for
// concurrent use: every method runs its own transaction and keeps per-call
// state inside it.
type Ledger struct {
	// afterScanLock is a test barrier: when set, RecordScan invokes it
	// inside the transaction right after taking the session row lock,
	// still holding it. Nil in production. It lets a test hold a scan
	// in flight deterministically while a Close races it.
	afterScanLock func()
	tx            txRunner
	points        ledgerPoints
	attend        ledgerAttendance
	courses       ledgerCourses
	rewards       ledgerRewards
	admin         ledgerAdmin
	scans         ledgerScanRecorder
	eligibility   *Eligibility
	pub           EventPublisher
	now           func() time.Time
	receipts      adjustmentReceiptStore
}

// AdjustmentKindPresetAdjust is the operation kind a bulk preset import
// records its receipts under (S04).
const AdjustmentKindPresetAdjust = "preset_adjust"

// adjustmentReceiptStore is the receipt seam AdjustIdempotent needs; the
// production points repository implements it, fakes may too. Nil receipts
// fall back to the plain Adjust path.
type adjustmentReceiptStore interface {
	EnsureAdjustmentOperation(ctx context.Context, q store.Querier, operationID, actorID uuid.UUID, kind, hash string) (string, error)
	AdjustmentTargetLedgerID(ctx context.Context, q store.Querier, operationID, actorID, studentID uuid.UUID, kind string) (int64, bool, error)
	InsertAdjustmentTarget(ctx context.Context, q store.Querier, operationID, actorID, studentID uuid.UUID, kind string, ledgerID int64, points int32) error
}

// NewLedger wires the module over injected repositories and transaction
// runner. pub may be nil where the caller publishes itself (the scan
// check-in event belongs to the check-in, not the award).
func NewLedger(tx txRunner, points ledgerPoints, attend ledgerAttendance, courses ledgerCourses, rewards ledgerRewards, admin ledgerAdmin, students ledgerStudents, checkins ledgerCheckIns, eligibility *Eligibility, pub EventPublisher) *Ledger {
	l := &Ledger{
		tx:          tx,
		points:      points,
		attend:      attend,
		courses:     courses,
		rewards:     rewards,
		admin:       admin,
		scans:       scanRecorder{students: students, checkins: checkins},
		eligibility: eligibility,
		pub:         pub,
		now:         time.Now,
	}
	if r, ok := points.(adjustmentReceiptStore); ok {
		l.receipts = r
	}
	return l
}

// decisionErr maps a refused domain decision to the typed wire error. The
// sentences stay the ones the UI already shows.
func decisionErr(d domain.AwardDecision) error {
	switch d.Code {
	case "LIMIT_REACHED":
		return errs.LimitReached()
	case "ALREADY_AWARDED":
		return errs.AlreadyAwarded()
	case "SESSION_CLOSED":
		return errs.SessionClosed()
	case "NOT_ENROLLED":
		return errs.NotEnrolled()
	case "NOT_CHECKED_IN":
		return errs.NotCheckedIn()
	default:
		return errs.Validation(d.Detail)
	}
}

// appendAndBalance is the shared tail of every write: append the entry, move
// the cached balance by the same signed delta. The caller audits after it,
// still inside the transaction.
func (l *Ledger) appendAndBalance(ctx context.Context, tx store.Querier, e domain.LedgerEntry) (int64, int32, error) {
	entryID, err := l.points.AppendEntry(ctx, tx, e)
	if err != nil {
		return 0, 0, err
	}
	balance, err := l.points.AddToBalance(ctx, tx, e.StudentID, e.Points)
	if err != nil {
		return 0, 0, err
	}
	return entryID, balance, nil
}

func (l *Ledger) lockBalance(ctx context.Context, tx store.Querier, studentID uuid.UUID) (int32, error) {
	balance, err := l.attend.LockBalance(ctx, tx, studentID)
	if err != nil {
		if store.IsNotFound(err) {
			return 0, errs.NotFound("student")
		}
		return 0, err
	}
	return balance, nil
}

// AwardClass gives a student class points from the room. The session is
// re-read inside the transaction, so the open check and the caps judge the
// class as it is now, not as a caller loaded it before the transaction.
func (l *Ledger) AwardClass(ctx context.Context, sessionID int64, studentID uuid.UUID, pts int32, actor domain.User) (Result, error) {
	return l.AwardClassWithOperation(ctx, sessionID, studentID, pts, actor, uuid.Nil)
}

// AwardClassWithOperation keeps each deliberate award distinct while making
// retries of the same teacher action safe. Legacy callers omit the key.
func (l *Ledger) AwardClassWithOperation(ctx context.Context, sessionID int64, studentID uuid.UUID, pts int32, actor domain.User, operationID uuid.UUID) (Result, error) {
	if !actor.Can(domain.PermClassAttendance) {
		return Result{}, errs.Forbidden("You do not have access to this part of the system.")
	}
	var result Result
	var replay bool
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		locked, err := l.scans.ShareSession(ctx, tx, sessionID)
		if store.IsNotFound(err) {
			return errs.NotFound("class")
		}
		if err != nil {
			return err
		}
		if !locked.CourseIsActive {
			return errs.SessionClosed()
		}
		// The student's enrolment and allowed-in state are read under the
		// same locks as the write: enrolled (or NOT_ENROLLED), and whether
		// the account is blocked (terminated or expired). The blocked fact
		// goes to the domain rule rather than being refused here, so the
		// roster and the write path answer from one rule.
		var blocked bool
		if err = tx.QueryRow(ctx, `select (not s.is_active) or (s.expires_at is not null and s.expires_at <= now()) from enrollments e join students s on s.id=e.student_id where e.course_id=$1 and e.student_id=$2 for share of e,s`, locked.CourseID, studentID).Scan(&blocked); store.IsNotFound(err) {
			return errs.NotEnrolled()
		} else if err != nil {
			return err
		}
		session, err := l.courses.CourseSessionsForAward(ctx, tx, sessionID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("class")
			}
			return err
		}
		var checkedIn bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from checkins where session_id=$1 and student_id=$2)`, session.ID, studentID).Scan(&checkedIn); err != nil {
			return err
		}
		if _, err := l.lockBalance(ctx, tx, studentID); err != nil {
			return err
		}
		// Same-student retries serialize on the balance lock. Check the
		// receipt before reevaluating a cap the original award may have filled.
		result, replay, err = previousWrite(ctx, tx, actor.ID, operationID, studentID, pts, sessionID, "")
		if err != nil || replay {
			return err
		}
		thisSession, fromCampaign, err := l.eligibility.CountsForClassAward(ctx, tx, session, studentID)
		if err != nil {
			return err
		}
		decision := l.eligibility.DecideManualClassAward(session, thisSession, fromCampaign, pts, checkedIn, blocked)
		if !decision.Allowed {
			return decisionErr(decision)
		}

		campaignID, courseID, sessID := session.CampaignID, session.CourseID, session.ID
		entryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:   studentID,
			Points:      pts,
			Origin:      domain.OriginClass,
			CampaignID:  &campaignID,
			CourseID:    &courseID,
			SessionID:   &sessID,
			Description: fmt.Sprintf("Class attendance: %s", session.Name),
			ActorID:     &actor.ID,
		})
		if err != nil {
			return err
		}
		if err := saveWrite(ctx, tx, actor.ID, operationID, entryID, balance); err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActAward, Entity: "student", EntityID: studentID.String(), Before: nil, After: map[string]any{"points": pts, "session_id": session.ID, "campaign_id": session.CampaignID, "balance": balance}}); err != nil {
			return err
		}
		result = Result{
			EntryID: entryID, StudentID: studentID, Points: pts, Balance: balance,
			Origin: domain.OriginClass, CampaignID: &campaignID, CampaignName: session.Campaign.Name,
			SessionID: &sessID,
		}
		return nil
	})
	if err != nil {
		return Result{}, errs.As(err)
	}
	if !replay && l.pub != nil {
		l.pub.PublishCheckin(CheckinEvent{
			SessionID: sessionID, StudentID: studentID,
			PointsAwarded: &pts, AwardedBy: actor.FullName,
		})
	}
	return result, nil
}

// AwardScan gives the class points a scan earns when the campaign is an
// attendance campaign with a limit of one. Anything else is the teacher's to
// award, and says so by name instead of by silent nil.
func (l *Ledger) AwardScan(ctx context.Context, sessionID int64, studentID uuid.UUID) (ScanResult, error) {
	var result ScanResult
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		r, err := l.awardScanTx(ctx, tx, sessionID, studentID)
		result = r
		return err
	})
	if err != nil {
		return ScanResult{Outcome: ScanFailed}, errs.As(err)
	}
	return result, nil
}

func automaticScanAward(c domain.Campaign) bool {
	return c.Kind == domain.KindAttendance && c.LimitPerStudent != nil && *c.LimitPerStudent == 1
}

// awardScanTx is AwardScan's body inside a caller's transaction. RecordScan
// runs it in the same transaction as the check-in insert, so a
// failed award rolls the check-in back with it: a scan either lands whole
// (check-in plus any award) or not at all, and the student can simply scan
// again. Refusals and skips are outcomes, not errors, and commit the
// check-in alone, exactly as AwardScan always has.
func (l *Ledger) awardScanTx(ctx context.Context, tx store.Querier, sessionID int64, studentID uuid.UUID) (ScanResult, error) {
	session, err := l.courses.CourseSessionsForAward(ctx, tx, sessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return ScanResult{}, errs.NotFound("class")
		}
		return ScanResult{}, err
	}
	campaign := session.Campaign
	if !automaticScanAward(campaign) {
		return ScanResult{Outcome: ScanSkipped}, nil
	}
	if _, err := l.lockBalance(ctx, tx, studentID); err != nil {
		return ScanResult{}, err
	}
	// The student's own allowed-in state is the same fact the manual door
	// and the roster use; a blocked account is refused as a named outcome,
	// never awarded.
	blocked, err := l.scans.StudentBlockedQ(ctx, tx, studentID)
	if err != nil {
		return ScanResult{}, err
	}
	thisSession, fromCampaign, err := l.eligibility.CountsForClassAward(ctx, tx, session, studentID)
	if err != nil {
		return ScanResult{}, err
	}
	decision := l.eligibility.DecideClassAward(session, thisSession, fromCampaign, campaign.Points, blocked)
	if !decision.Allowed {
		return ScanResult{Outcome: ScanRefused, Code: decision.Code}, nil
	}

	campaignID, courseID, sessID := session.CampaignID, session.CourseID, session.ID
	entryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
		StudentID:   studentID,
		Points:      campaign.Points,
		Origin:      domain.OriginClass,
		CampaignID:  &campaignID,
		CourseID:    &courseID,
		SessionID:   &sessID,
		Description: "Checked in",
	})
	if err != nil {
		return ScanResult{}, err
	}
	if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: nil, Action: ActAward, Entity: "student", EntityID: studentID.String(), Before: nil, After: map[string]any{"points": campaign.Points, "session_id": session.ID, "campaign_id": session.CampaignID, "balance": balance}}); err != nil {
		return ScanResult{}, err
	}
	return ScanResult{
		Result: Result{
			EntryID: entryID, StudentID: studentID, Points: campaign.Points, Balance: balance,
			Origin: domain.OriginClass, CampaignID: &campaignID, CampaignName: campaign.Name,
			SessionID: &sessID,
		},
		Outcome: ScanAwarded,
	}, nil
}

// ScanCommand is one proven scan to record: the ids the Capability
// proof established, the source door ("qr" or "login"), and the QR
// rotation the token carried (nil for a tokenless class check-in).
type ScanCommand struct {
	SessionID int64
	CourseID  int64
	StudentID uuid.UUID
	Source    string
	Rotation  *int32
	// Generation is the QR cycle generation the token carried (finding
	// 09). Required for a "qr" scan post-cutover and revalidated under
	// the session lock; nil for a tokenless "login" check-in, which is
	// judged on enrolment and live status only.
	Generation *int64
}

// RecordedScan is what recording a scan did: whether the check-in row
// already existed, and the scan award's outcome when it did not.
type RecordedScan struct {
	Already bool
	Scan    ScanResult
}

// RecordScan records one proven scan and awards it in ONE transaction:
// enrolment recheck, check-in insert, then the scan award. A duplicate
// commits as already; a skipped or refused award commits the check-in
// alone (the teacher awards by hand); a hard award failure rolls the
// check-in back with it, so the student simply scans again.
func (l *Ledger) RecordScan(ctx context.Context, cmd ScanCommand) (RecordedScan, error) {
	var recorded RecordedScan
	err := l.tx.InTx(ctx, func(q store.Querier) error {
		// Finding 08: the session row lock serialises this scan against
		// every room transition (close/reopen/rotate/restart take the
		// same lock first). Everything below is re-read or rechecked
		// under the lock -- live status, the session's own course, and
		// (for a QR scan) the current rotation -- so a close that
		// committed while the proof was in flight refuses here with no
		// check-in, no points and (the caller publishes only after this
		// returns) no event. A scan that locked first commits whole,
		// and the waiting transition then re-reads after it.
		locked, err := l.scans.ShareSession(ctx, q, cmd.SessionID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("class")
			}
			return err
		}
		if l.afterScanLock != nil {
			l.afterScanLock()
		}
		if locked.Status != domain.StatusLive || locked.QRPaused || !locked.CourseIsActive {
			return errs.SessionClosed()
		}
		if cmd.CourseID != 0 && cmd.CourseID != locked.CourseID {
			return errs.NotEnrolled()
		}
		enrolled, err := l.scans.IsEnrolledQ(ctx, q, locked.CourseID, cmd.StudentID)
		if err != nil {
			return err
		}
		if !enrolled {
			return errs.NotEnrolled()
		}
		// The allowed-in state is rechecked inside the transaction too: a
		// termination committed after the proof loaded the student must not
		// record a check-in or award points.
		blocked, err := l.scans.StudentBlockedQ(ctx, q, cmd.StudentID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotEnrolled()
			}
			return err
		}
		if blocked {
			return errs.NotEnrolled()
		}
		if cmd.Source != "login" {
			// Write-time QR state (finding 09): the generation must be the
			// locked session's current cycle and the rotation still
			// current-or-previous within it. A missing generation on a QR
			// scan is refused, never silently accepted. Tokenless login
			// scans skip this block entirely.
			if cmd.Generation == nil || cmd.Rotation == nil {
				return errs.QRExpired()
			}
			if err := qr.CheckGeneration(qr.Token{Generation: *cmd.Generation}, locked.Generation); err != nil {
				return err
			}
			current, err := l.scans.CurrentRotationQ(ctx, q, cmd.SessionID)
			if err != nil {
				return err
			}
			if err := qr.CheckRotation(qr.Token{Rotation: int16(*cmd.Rotation)}, current); err != nil {
				return err
			}
		}
		var rotation *int16
		if cmd.Rotation != nil {
			r := int16(*cmd.Rotation)
			rotation = &r
		}
		_, already, err := l.scans.CheckIn(ctx, q, cmd.SessionID, cmd.StudentID, cmd.Source, rotation, nil, nil)
		if err != nil {
			return err
		}
		recorded.Already = already
		if already {
			return nil
		}
		scan, err := l.awardScanTx(ctx, q, cmd.SessionID, cmd.StudentID)
		if err != nil {
			return err
		}
		recorded.Scan = scan
		return nil
	})
	if err != nil {
		return RecordedScan{}, errs.As(err)
	}
	return recorded, nil
}

// AwardCampaign gives a student the campaign's points. The amount is the
// campaign's, never a caller's, under the same balance lock as a class award.
func (l *Ledger) AwardCampaign(ctx context.Context, campaignID int64, studentID uuid.UUID, actor domain.User, operation ...uuid.UUID) (Result, error) {
	var receipt []uuid.UUID
	if len(operation) > 0 && operation[0] != uuid.Nil {
		receipt = []uuid.UUID{uuid.NewSHA1(actor.ID, []byte(fmt.Sprintf("manual:%d:%s", campaignID, operation[0])))}
	}
	res, _, err := l.awardCampaign(ctx, campaignID, studentID, actor, nil, receipt...)
	return res, err
}

// AwardEnrollment is AwardCampaign for the enrolment auto-award: the same
// write, but the entry names the course the student joined, so the movement
// ledger can show the course the way the source system's does.
//
// alreadyPaid reports that this enrollment episode already paid, so the
// enrolment write can be retried safely: enrolment commits before the award
// runs, so a crash in between is completed by enrolling again -- earlier
// students in the batch report alreadyPaid instead of being paid twice
// (including under unlimited campaigns). Callers must still surface real
// refusals (limit reached by a manual award, inactive campaign) as errors.
func (l *Ledger) AwardEnrollment(ctx context.Context, campaignID int64, studentID uuid.UUID, actor domain.User, courseID int64) (Result, bool, error) {
	return l.awardCampaign(ctx, campaignID, studentID, actor, &courseID)
}

func (l *Ledger) awardCampaign(ctx context.Context, campaignID int64, studentID uuid.UUID, actor domain.User, courseID *int64, operation ...uuid.UUID) (Result, bool, error) {
	var result Result
	var alreadyPaid bool
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		campaign, err := l.attend.CampaignByID(ctx, tx, campaignID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("campaign")
			}
			return err
		}
		if !campaign.IsActive {
			return errs.Conflict("That campaign is not active.")
		}
		if campaign.Kind == domain.KindAttendance {
			return errs.Conflict("An attendance campaign awards through a class, not directly.")
		}
		if campaign.Kind == domain.KindSpecifyCourse {
			// A specify-course campaign pays only students of the courses it
			// is attached to (the course form's Other links). Awarding it to
			// anyone else would turn a course rule into a global one.
			courseIDs, err := l.admin.CampaignCourseIDs(ctx, tx, campaignID)
			if err != nil {
				return err
			}
			if len(courseIDs) == 0 {
				return errs.Conflict("Attach this campaign to a course before awarding it.")
			}
			enrolled := false
			for _, courseID := range courseIDs {
				ok, err := l.scans.IsEnrolledQ(ctx, tx, courseID, studentID)
				if err != nil {
					return err
				}
				if ok {
					enrolled = true
					break
				}
			}
			if !enrolled {
				return errs.NotEnrolled()
			}
		}
		if _, err := l.lockBalance(ctx, tx, studentID); err != nil {
			return err
		}
		if len(operation) > 0 {
			tag, err := tx.Exec(ctx, `insert into campaign_import_receipts(operation_id,student_id) values($1,$2) on conflict do nothing`, operation[0], studentID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				alreadyPaid = true
				return nil
			}
		}
		if courseID != nil {
			// Enrolment award (courseID set): a retry of an enrolment whose
			// award already landed reports alreadyPaid instead of paying
			// twice. Probed under the balance lock, so concurrent attempts
			// for the same student serialise here.
			paid, err := l.points.EnrollmentAwardPaid(ctx, tx, studentID, campaignID, *courseID)
			if err != nil {
				return err
			}
			if paid {
				alreadyPaid = true
				return nil
			}
		}
		already, err := l.eligibility.CountForCampaignAward(ctx, tx, campaignID, studentID)
		if err != nil {
			return err
		}
		decision := l.eligibility.DecideCampaignAward(campaign, already)
		if !decision.Allowed {
			return decisionErr(decision)
		}
		entryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:     studentID,
			Points:        campaign.Points,
			Origin:        domain.OriginCampaign,
			CampaignID:    &campaignID,
			CampaignLimit: campaign.LimitPerStudent,
			CourseID:      courseID,
			Description:   "Campaign: " + campaign.Name,
			ActorID:       &actor.ID,
		})
		if err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActCampaignAward, Entity: "student", EntityID: studentID.String(), Before: nil, After: map[string]any{"campaign_id": campaignID, "points": campaign.Points, "balance": balance}}); err != nil {
			return err
		}
		result = Result{
			EntryID: entryID, StudentID: studentID, Points: campaign.Points, Balance: balance,
			Origin: domain.OriginCampaign, CampaignID: &campaignID, CampaignName: campaign.Name, CourseID: courseID,
		}
		return nil
	})
	if err != nil {
		return Result{}, false, errs.As(err)
	}
	return result, alreadyPaid, nil
}

// Correct reverses a ledger entry by appending its negation. The
// already-corrected probe runs after the balance lock, so two concurrent
// correctors serialise on the student's row and only the first reverses.
// Redemption spends are refused here: crediting one back without moving the
// redemption would refund a reward still awaiting (or already delivered),
// and a second refund through the redemption transition would double-pay.
// Redemption money moves only through Refund's status transition.
func (l *Ledger) Correct(ctx context.Context, entryID int64, reason string, actor domain.User) (Result, error) {
	if !actor.Can(domain.PermClassAttendance) {
		return Result{}, errs.Forbidden("You do not have access to this part of the system.")
	}
	var result Result
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		original, err := l.points.EntryByID(ctx, tx, entryID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("award")
			}
			return err
		}
		if original.CorrectsEntryID != nil {
			return errs.Conflict("A correction cannot itself be corrected. Award again instead.")
		}
		current, err := l.lockBalance(ctx, tx, original.StudentID)
		if err != nil {
			return err
		}
		already, err := l.points.ExistsCorrectionForEntry(ctx, tx, entryID)
		if err != nil {
			return err
		}
		if already {
			return errs.Conflict("This award was already corrected.")
		}
		// A redemption-origin or redemption-linked entry is a spend (or its
		// like), never a generic award: refuse it under the balance lock,
		// whatever the redemption's status, and leave balance, ledger and
		// redemption untouched. The origin arm also catches spend rows
		// written before redemption_id existed (migration 0008).
		if original.Origin == domain.OriginRedemption || original.RedemptionID != nil {
			return errs.Conflict("A reward redemption cannot be corrected here; it is handled through the redemption itself.")
		}

		delta := -original.Points
		// Reversing an award the student has already spent would drive the
		// balance negative. Judge that here, on the locked balance, and say
		// so as a field error -- the alternative is the balance>=0 check
		// constraint surfacing as a raw 500 (the Adjust path already
		// pre-checks the same floor).
		if current+delta < 0 {
			return errs.FieldValidation("points",
				fmt.Sprintf("That would take the balance below zero. The student has %d.", current))
		}
		correctsID := original.ID
		desc := "Correction: " + original.Description
		if reason != "" {
			desc = "Correction: " + reason
		}
		newEntryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:       original.StudentID,
			Points:          delta,
			Origin:          original.Origin,
			CampaignID:      original.CampaignID,
			CampaignLimit:   original.CampaignLimit,
			CourseID:        original.CourseID,
			SessionID:       original.SessionID,
			RewardID:        original.RewardID,
			RedemptionID:    original.RedemptionID,
			Description:     desc,
			CorrectsEntryID: &correctsID,
			ActorID:         &actor.ID,
		})
		if err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActCorrect, Entity: "student", EntityID: original.StudentID.String(), Before: map[string]any{"entry_id": original.ID, "points": original.Points}, After: map[string]any{"reversal": delta, "reason": desc, "balance": balance}}); err != nil {
			return err
		}
		result = Result{
			EntryID: newEntryID, StudentID: original.StudentID, Points: delta, Balance: balance,
			Origin: original.Origin, CampaignID: original.CampaignID, SessionID: original.SessionID,
			CorrectsEntryID: &correctsID, RewardID: original.RewardID, RedemptionID: original.RedemptionID,
		}
		return nil
	})
	if err != nil {
		return Result{}, errs.As(err)
	}
	return result, nil
}

// Call after locking the balance, so a same-student retry sees the first
// commit. A collision on another student rolls back at saveWrite.
func previousWrite(ctx context.Context, tx store.Querier, actor, operation, student uuid.UUID, points int32, session int64, reason string) (Result, bool, error) {
	if operation == uuid.Nil {
		return Result{}, false, nil
	}
	var res Result
	var description string
	err := tx.QueryRow(ctx, `
		select l.id, l.student_id, l.session_id, l.points, l.description, l.campaign_id, r.balance
		from ledger_write_receipts r join points_ledger l on l.id=r.ledger_id
		where r.actor_id=$1 and r.operation_id=$2`, actor, operation).
		Scan(&res.EntryID, &res.StudentID, &res.SessionID, &res.Points, &description, &res.CampaignID, &res.Balance)
	if store.IsNotFound(err) {
		return Result{}, false, nil
	}
	if err != nil {
		return Result{}, false, err
	}
	same := res.StudentID == student && res.Points == points
	if session != 0 {
		res.Origin = domain.OriginClass
		same = same && res.SessionID != nil && *res.SessionID == session
	} else {
		res.Origin = domain.OriginAdjustment
		same = same && res.SessionID == nil && description == reason
	}
	if !same {
		return Result{}, false, errs.Conflict("This operation was already used for a different points change.")
	}
	return res, true, nil
}

func saveWrite(ctx context.Context, tx store.Querier, actor, operation uuid.UUID, entryID int64, balance int32) error {
	if operation == uuid.Nil {
		return nil
	}
	tag, err := tx.Exec(ctx, `
		insert into ledger_write_receipts(actor_id, operation_id, ledger_id, balance)
		values ($1,$2,$3,$4) on conflict do nothing`, actor, operation, entryID, balance)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errs.Conflict("This operation was already used for a different points change.")
	}
	return nil
}

// Adjust writes a manual correction with a required reason. The below-zero
// floor is judged on the locked balance, so concurrent adjustments cannot
// both pass against a stale read.
func (l *Ledger) Adjust(ctx context.Context, studentID uuid.UUID, pts int32, reason string, actor domain.User) (Result, error) {
	return l.AdjustWithOperation(ctx, studentID, pts, reason, actor, uuid.Nil)
}

func (l *Ledger) AdjustWithOperation(ctx context.Context, studentID uuid.UUID, pts int32, reason string, actor domain.User, operationID uuid.UUID) (Result, error) {
	if pts == 0 {
		return Result{}, errs.FieldValidation("points", "Points cannot be zero.")
	}
	if pts > domain.MaxAwardPoints || pts < -domain.MaxAwardPoints {
		return Result{}, errs.FieldValidation("points", "That is more than a single adjustment allows.")
	}
	if len(reason) < 3 {
		return Result{}, errs.FieldValidation("reason", "Add a reason. It is part of the audit trail.")
	}

	var result Result
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		current, err := l.lockBalance(ctx, tx, studentID)
		if err != nil {
			return err
		}
		var replay bool
		result, replay, err = previousWrite(ctx, tx, actor.ID, operationID, studentID, pts, 0, reason)
		if err != nil || replay {
			return err
		}
		if current+pts < 0 {
			return errs.FieldValidation("points",
				fmt.Sprintf("That would take the balance below zero. The student has %d.", current))
		}
		entryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:   studentID,
			Points:      pts,
			Origin:      domain.OriginAdjustment,
			Description: reason,
			ActorID:     &actor.ID,
		})
		if err != nil {
			return err
		}
		if err := saveWrite(ctx, tx, actor.ID, operationID, entryID, balance); err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActAdjust, Entity: "student", EntityID: studentID.String(), Before: nil, After: map[string]any{"points": pts, "balance": balance}}); err != nil {
			return err
		}
		result = Result{
			EntryID: entryID, StudentID: studentID, Points: pts, Balance: balance,
			Origin: domain.OriginAdjustment,
		}
		return nil
	})
	if err != nil {
		return Result{}, errs.As(err)
	}
	return result, nil
}

// AdjustIdempotent is Adjust bound to a client operation id (S04): the
// receipt, the audit row, the ledger entry and the balance move commit in
// one transaction. Replaying the same operation for a student who already
// applied returns already=true without a second effect; the same operation
// id with a different payload hash is a conflict. Without a receipt store
// (or a nil operation id) it is exactly Adjust.
func (l *Ledger) AdjustIdempotent(ctx context.Context, studentID uuid.UUID, pts int32, reason string, actor domain.User, operationID uuid.UUID, opHash string) (Result, bool, error) {
	if l.receipts == nil || operationID == uuid.Nil {
		res, err := l.Adjust(ctx, studentID, pts, reason, actor)
		return res, false, err
	}
	if pts == 0 {
		return Result{}, false, errs.FieldValidation("points", "Points cannot be zero.")
	}
	if pts > domain.MaxAwardPoints || pts < -domain.MaxAwardPoints {
		return Result{}, false, errs.FieldValidation("points", "That is more than a single adjustment allows.")
	}
	if len(reason) < 3 {
		return Result{}, false, errs.FieldValidation("reason", "Add a reason. It is part of the audit trail.")
	}

	var result Result
	already := false
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		existingHash, err := l.receipts.EnsureAdjustmentOperation(ctx, tx, operationID, actor.ID, AdjustmentKindPresetAdjust, opHash)
		if err != nil {
			return err
		}
		if existingHash != opHash {
			return errs.Conflict("That operation was already used for a different request. Start a new import to apply it again.")
		}
		// Serialize per student BEFORE the target recheck (S04): two
		// concurrent submissions of the same operation both pass an
		// early exists-check, then race to insert the receipt. Taking
		// the balance lock first makes the loser wait, and its recheck
		// below then sees the winner's committed target and reports
		// already-applied instead of surfacing a PK rollback error.
		current, err := l.lockBalance(ctx, tx, studentID)
		if err != nil {
			return err
		}
		if _, found, err := l.receipts.AdjustmentTargetLedgerID(ctx, tx, operationID, actor.ID, studentID, AdjustmentKindPresetAdjust); err != nil {
			return err
		} else if found {
			already = true
			return nil
		}
		if current+pts < 0 {
			return errs.FieldValidation("points",
				fmt.Sprintf("That would take the balance below zero. The student has %d.", current))
		}
		entryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:   studentID,
			Points:      pts,
			Origin:      domain.OriginAdjustment,
			Description: reason,
			ActorID:     &actor.ID,
		})
		if err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActAdjust, Entity: "student", EntityID: studentID.String(), Before: nil, After: map[string]any{"points": pts, "balance": balance, "operation_id": operationID.String()}}); err != nil {
			return err
		}
		if err := l.receipts.InsertAdjustmentTarget(ctx, tx, operationID, actor.ID, studentID, AdjustmentKindPresetAdjust, entryID, pts); err != nil {
			return err
		}
		result = Result{
			EntryID: entryID, StudentID: studentID, Points: pts, Balance: balance,
			Origin: domain.OriginAdjustment,
		}
		return nil
	})
	if err != nil {
		return Result{}, false, errs.As(err)
	}
	return result, already, nil
}

// Redeem spends a student's points on a reward and returns the outcome
// both the student pocket and the staff door show. The unpacking of the
// spend Result lives here, once, instead of in each caller.
func (l *Ledger) Redeem(ctx context.Context, studentID uuid.UUID, rewardID int64, expectedPoints *int32) (Redeemed, error) {
	res, err := l.spend(ctx, studentID, rewardID, expectedPoints)
	if err != nil {
		return Redeemed{}, err
	}
	return Redeemed{RedemptionID: *res.RedemptionID, Points: -res.Points, Balance: res.Balance}, nil
}

// Spend takes a reward's cost from a student's balance and creates the
// redemption it pays for, in one transaction. The actor is the ledger's null:
// both the staff and the student route record the student as the actor.
func (l *Ledger) Spend(ctx context.Context, studentID uuid.UUID, rewardID int64) (Result, error) {
	return l.spend(ctx, studentID, rewardID, nil)
}

func (l *Ledger) spend(ctx context.Context, studentID uuid.UUID, rewardID int64, expectedPoints *int32) (Result, error) {
	var result Result
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		reward, err := l.rewards.RewardByIDTx(ctx, tx, rewardID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("reward")
			}
			return err
		}
		if domain.RewardStateAt(reward.IsActive, reward.StartsOn, reward.EndsOn, l.now()) != domain.RewardLive {
			return errs.Conflict("That reward is not available right now.")
		}
		// Compare against the exact cost used for the debit. An open sheet
		// (or a cancellation Undo) may outlive a change to the catalogue.
		if expectedPoints != nil && *expectedPoints != reward.Points {
			return errs.FieldValidation("expected_points", "The cost changed. Check the new cost before redeeming.")
		}
		balance, err := l.lockBalance(ctx, tx, studentID)
		if err != nil {
			return err
		}
		// One redemption per student and reward while it is awaiting or
		// delivered — the rule the catalogue already shows. Re-checked here,
		// under the balance lock and before any insert, so concurrent spends
		// serialise on the lock and the loser refuses instead of duplicating
		// the winner's redemption and debit.
		alreadyRedeemed, err := l.rewards.ActiveRedemptionExists(ctx, tx, studentID, rewardID)
		if err != nil {
			return err
		}
		if alreadyRedeemed {
			return errs.Conflict("You already have this reward.")
		}
		if balance < reward.Points {
			return errs.InsufficientPoints()
		}
		redemptionID, err := l.rewards.CreateRedemption(ctx, tx, studentID, rewardID, reward.Points)
		if err != nil {
			return err
		}
		entryID, newBalance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:    studentID,
			Points:       -reward.Points,
			Origin:       domain.OriginRedemption,
			RewardID:     &rewardID,
			RedemptionID: &redemptionID,
			Description:  "Redeemed: " + reward.Name,
		})
		if err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: nil, Action: ActRedeem, Entity: "student", EntityID: studentID.String(), Before: nil, After: map[string]any{"reward_id": rewardID, "points": reward.Points, "redemption_id": redemptionID, "balance": newBalance}}); err != nil {
			return err
		}
		result = Result{
			EntryID: entryID, StudentID: studentID, Points: -reward.Points, Balance: newBalance,
			Origin: domain.OriginRedemption, RewardID: &rewardID, RedemptionID: &redemptionID,
		}
		return nil
	})
	if err != nil {
		return Result{}, errs.As(err)
	}
	return result, nil
}

// Refund reverses a not-yet-delivered redemption a student cancels: the
// status flips and the spend is corrected by a new signed row, atomically.
// The balance lock is taken first and ownership and status are read under
// it, so a double-cancel serialises and the loser sees the flipped status.
func (l *Ledger) Refund(ctx context.Context, studentID uuid.UUID, redemptionID int64) (Result, error) {
	var result Result
	err := l.tx.InTx(ctx, func(tx store.Querier) error {
		if _, err := l.lockBalance(ctx, tx, studentID); err != nil {
			return err
		}
		row, err := l.rewards.RedemptionForStudent(ctx, tx, redemptionID, studentID)
		if err != nil {
			if errors.Is(err, store.ErrNotYours) || store.IsNotFound(err) {
				// One message for "not yours" and "does not exist", so a
				// student cannot enumerate other students' redemptions.
				return errs.NotFound("redemption")
			}
			return err
		}
		if row.Status != domain.RedemptionAwaiting {
			return errs.Conflict("This reward was already handled. Ask the office.")
		}
		spendID, err := l.rewards.SpendEntryID(ctx, tx, redemptionID)
		if err != nil {
			return err
		}
		already, err := l.points.ExistsCorrectionForEntry(ctx, tx, spendID)
		if err != nil {
			return err
		}
		if already {
			return errs.Conflict("This reward was already handled. Ask the office.")
		}
		if err := l.rewards.SetRedemptionStatus(ctx, tx, redemptionID,
			domain.RedemptionCancelled, "Cancelled by the student", nil); err != nil {
			// A concurrent staff decision (delivered/rejected) may have
			// landed after our status read; the guarded update reports it
			// as ErrNotAwaiting rather than overwriting it. Same sentence
			// as the status check above, so no refund entry is written.
			if errors.Is(err, store.ErrNotAwaiting) {
				return errs.Conflict("This reward was already handled. Ask the office.")
			}
			return err
		}
		rewardID := row.RewardID
		entryID, balance, err := l.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:       studentID,
			Points:          row.Points,
			Origin:          domain.OriginRedemption,
			RewardID:        &rewardID,
			RedemptionID:    &redemptionID,
			Description:     "Cancelled: " + row.RewardName,
			CorrectsEntryID: &spendID,
		})
		if err != nil {
			return err
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: nil, Action: ActCancel, Entity: "redemption", EntityID: strconv.FormatInt(redemptionID, 10), Before: map[string]any{"status": "awaiting", "points": row.Points}, After: map[string]any{"status": "cancelled", "refunded": row.Points, "balance": balance}}); err != nil {
			return err
		}
		result = Result{
			EntryID: entryID, StudentID: studentID, Points: row.Points, Balance: balance,
			Origin: domain.OriginRedemption, CorrectsEntryID: &spendID,
			RewardID: &rewardID, RedemptionID: &redemptionID,
		}
		return nil
	})
	if err != nil {
		return Result{}, errs.As(err)
	}
	return result, nil
}

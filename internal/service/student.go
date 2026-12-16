package service

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Student is the student pocket reads and spends: home, course detail,
// catalogue, redeem, cancel, and the student's own profile. It consumes an
// already-proven Student — proving identity (issue, resolve, renew, revoke)
// is the Capability module's job, in capability.go.
//
// A student is not a staff member with fewer permissions. Nothing here can
// read a roster, award points or reach a staff route.
// Consumer interfaces for Student: exactly the repository methods it calls.
type studentStudents interface {
	IsEnrolled(ctx context.Context, courseID int64, studentID uuid.UUID) (bool, error)
	ClassPoints(ctx context.Context, studentID uuid.UUID) (int32, error)
}

type studentRewards interface {
	MyBag(ctx context.Context, studentID uuid.UUID) ([]store.RedemptionRow, error)
	RewardsForStudent(ctx context.Context, studentID uuid.UUID, now time.Time) ([]store.StudentReward, error)
}

type studentAttendance interface {
	MyClasses(ctx context.Context, studentID uuid.UUID) ([]store.ClassRow, error)
	HomeCourseSummaries(ctx context.Context, studentID uuid.UUID) ([]store.HomeCourseRow, error)
	CourseSessionsForStudent(ctx context.Context, courseID int64, studentID uuid.UUID) ([]store.CourseDetailRow, error)
	SessionPoints(ctx context.Context, sessionID int64) (int32, error)
	SessionState(ctx context.Context, session domain.Session, studentID uuid.UUID) (store.StudentSessionSnapshot, error)
}

type studentPoints interface {
	EntriesForMonth(ctx context.Context, studentID uuid.UUID, month string) (MonthEntries, error)
}

type studentCourses interface {
	Course(ctx context.Context, id int64) (domain.Course, error)
}

type Student struct {
	students studentStudents
	rewards  studentRewards
	attend   studentAttendance
	points   studentPoints
	courses  studentCourses
	ledger   *Ledger
	now      func() time.Time
}

// NewStudent wires the pocket module over injected repositories. now may
// be nil, meaning the real clock; tests pass a fake so term-progress dates
// are asserted against time itself.
func NewStudent(students studentStudents, rewards studentRewards, attend studentAttendance, points studentPoints, courses studentCourses, ledger *Ledger, now func() time.Time) *Student {
	if now == nil {
		now = time.Now
	}
	return &Student{
		students: students,
		rewards:  rewards,
		attend:   attend,
		points:   points,
		courses:  courses,
		ledger:   ledger,
		now:      now,
	}
}

// Class is one class as one student sees it.
type Class struct {
	SessionID    int64      `json:"session_id"`
	SessionName  string     `json:"session_name"`
	CourseID     int64      `json:"course_id"`
	CourseName   string     `json:"course_name"`
	Status       string     `json:"status"`
	StartsAt     *time.Time `json:"starts_at,omitempty"`
	Points       int32      `json:"points"`
	CheckedIn    bool       `json:"checked_in"`
	PointsEarned int32      `json:"points_earned"`
}

// Home is the student's own page when they are signed in: who they are, their
// credit, the classes they can walk into, and a per-course summary of the
// whole term (progress, attendance states, next session) for course cards.
type Home struct {
	Student domain.Student
	Classes []Class
	Courses []HomeCourse
}

// HomeCourse is one enrolled course as Home renders it: identity, teacher,
// cycle, server-counted progress, one attendance state per countable
// session (seq order, cancelled excluded), and the next session to come.
type HomeCourse struct {
	CourseID     int64
	CourseName   string
	TeacherName  string
	StartsOn     time.Time
	EndsOn       time.Time
	Attended     int32
	Held         int32
	Upcoming     int32
	PointsEarned int32
	Attendance   []HomeAttendance
	Next         *HomeNext
}

// HomeAttendance is one countable session's state for this student.
type HomeAttendance struct {
	Seq   int16  `json:"seq"`
	State string `json:"state"` // attended | missed | upcoming | live
}

// HomeNext is the earliest live-or-upcoming session of a course.
type HomeNext struct {
	SessionID   int64      `json:"session_id"`
	Seq         int16      `json:"seq"`
	SessionName string     `json:"session_name"`
	StartsAt    *time.Time `json:"starts_at,omitempty"`
	Points      int32      `json:"points"`
	Status      string     `json:"status"`
	CheckedIn   bool       `json:"checked_in"`
}

// Home returns the signed-in student's classes, live first.
func (s *Student) Home(ctx context.Context, student domain.Student) (Home, error) {
	rows, err := s.attend.MyClasses(ctx, student.ID)
	if err != nil {
		return Home{}, errs.Internal(err)
	}

	// Balance arrived on student: Capability.Resolve's session lookup already
	// joined point_balances for this very request, so Home does not spend a
	// second query re-reading a number it was handed.

	classes := make([]Class, 0, len(rows))
	for _, row := range rows {
		classes = append(classes, Class{
			SessionID:    row.SessionID,
			SessionName:  row.SessionName,
			CourseID:     row.CourseID,
			CourseName:   row.CourseName,
			Status:       string(row.Status),
			StartsAt:     row.StartsAt,
			Points:       row.Points,
			CheckedIn:    row.CheckedIn,
			PointsEarned: row.PointsEarned,
		})
	}

	courses, err := s.homeCourses(ctx, student.ID)
	if err != nil {
		return Home{}, errs.Internal(err)
	}

	return Home{Student: student, Classes: classes, Courses: courses}, nil
}

// sessionHeld classifies a session for term progress, the one rule every
// screen shares: held means it has started by now (live, closed, or a
// scheduled start that has passed); upcoming is the rest; cancelled is
// neither — the meeting is not happening.
func sessionHeld(status domain.SessionStatus, startsAt *time.Time, now time.Time) (held, upcoming bool) {
	switch {
	case status == domain.StatusCancelled:
		return false, false
	case status == domain.StatusLive || status == domain.StatusClosed ||
		(startsAt != nil && !startsAt.After(now)):
		return true, false
	default:
		return false, true
	}
}

// homeCourses aggregates the per-session summary rows into one HomeCourse
// per enrolled course, counting with the same rules as CourseDetail.
func (s *Student) homeCourses(ctx context.Context, studentID uuid.UUID) ([]HomeCourse, error) {
	rows, err := s.attend.HomeCourseSummaries(ctx, studentID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	courses := make([]HomeCourse, 0, 4)
	index := map[int64]int{}
	for _, row := range rows {
		i, ok := index[row.CourseID]
		if !ok {
			courses = append(courses, HomeCourse{
				CourseID: row.CourseID, CourseName: row.CourseName,
				TeacherName: row.TeacherName, StartsOn: row.StartsOn, EndsOn: row.EndsOn,
				Attendance: make([]HomeAttendance, 0, 12),
			})
			i = len(courses) - 1
			index[row.CourseID] = i
		}
		if row.SessionID == 0 {
			continue // enrolled course with no sessions yet
		}
		c := &courses[i]
		if row.CheckedIn {
			c.Attended++
		}
		c.PointsEarned += row.PointsEarned
		held, upcoming := sessionHeld(row.Status, row.StartsAt, now)
		switch {
		case held:
			c.Held++
		case upcoming:
			c.Upcoming++
		}
		if row.Status != domain.StatusCancelled {
			state := "upcoming"
			switch {
			case row.Status == domain.StatusLive:
				state = "live"
			case held && row.CheckedIn:
				state = "attended"
			case held:
				state = "missed"
			}
			c.Attendance = append(c.Attendance, HomeAttendance{Seq: row.Seq, State: state})
		}
		if row.Status == domain.StatusLive || (row.Status == domain.StatusScheduled && upcoming) {
			cand := &HomeNext{
				SessionID: row.SessionID, Seq: row.Seq, SessionName: row.SessionName,
				StartsAt: row.StartsAt, Points: row.Points,
				Status: string(row.Status), CheckedIn: row.CheckedIn,
			}
			if c.Next == nil || nextIsEarlier(cand, row.Seq, c.Next) {
				c.Next = cand
			}
		}
	}
	return courses, nil
}

// nextIsEarlier orders next-session candidates: dated sessions by start,
// undated after dated, ties by seq (the stored seq rides the candidate's
// predecessor comparison through row order, so equal starts keep the
// first-seen — lowest seq — candidate).
func nextIsEarlier(cand *HomeNext, _ int16, current *HomeNext) bool {
	if cand.StartsAt == nil {
		return false
	}
	if current.StartsAt == nil {
		return true
	}
	return cand.StartsAt.Before(*current.StartsAt)
}

// CourseDetailSession is one session of one course as an enrolled student
// sees it on the course page: every status, past and future, because the
// page's job is the whole term, not only what can be checked into now.
type CourseDetailSession struct {
	SessionID    int64      `json:"session_id"`
	Seq          int16      `json:"seq"`
	SessionName  string     `json:"session_name"`
	Status       string     `json:"status"`
	StartsAt     *time.Time `json:"starts_at,omitempty"`
	EndsAt       *time.Time `json:"ends_at,omitempty"`
	Points       int32      `json:"points"`
	CheckedIn    bool       `json:"checked_in"`
	PointsEarned int32      `json:"points_earned"`
}

// CourseProgress is the term so far, counted here once so every screen
// agrees. Held means started by now (live, closed, or a scheduled start
// that has passed) and not cancelled; upcoming is everything not held and
// not cancelled.
type CourseProgress struct {
	Attended     int32 `json:"attended"`
	Held         int32 `json:"held"`
	PointsEarned int32 `json:"points_earned"`
	Upcoming     int32 `json:"upcoming"`
}

// CourseDetail is one enrolled course with its sessions and its progress.
type CourseDetail struct {
	Course   domain.Course
	Progress CourseProgress
	Sessions []CourseDetailSession
}

// CourseDetail returns one course for an enrolled student. A course the
// student is not enrolled in answers NotFound, the same as a course that
// does not exist: the page is theirs, and other courses are not enumerated.
func (s *Student) CourseDetail(ctx context.Context, student domain.Student, courseID int64) (CourseDetail, error) {
	enrolled, err := s.students.IsEnrolled(ctx, courseID, student.ID)
	if err != nil {
		return CourseDetail{}, errs.Internal(err)
	}
	if !enrolled {
		return CourseDetail{}, errs.NotFound("course")
	}

	course, err := s.courses.Course(ctx, courseID)
	if err != nil {
		if store.IsNotFound(err) {
			return CourseDetail{}, errs.NotFound("course")
		}
		return CourseDetail{}, errs.Internal(err)
	}

	rows, err := s.attend.CourseSessionsForStudent(ctx, courseID, student.ID)
	if err != nil {
		return CourseDetail{}, errs.Internal(err)
	}

	now := s.now()
	detail := CourseDetail{Course: course, Sessions: make([]CourseDetailSession, 0, len(rows))}
	for _, row := range rows {
		detail.Sessions = append(detail.Sessions, CourseDetailSession{
			SessionID:    row.SessionID,
			Seq:          row.Seq,
			SessionName:  row.SessionName,
			Status:       string(row.Status),
			StartsAt:     row.StartsAt,
			EndsAt:       row.EndsAt,
			Points:       row.Points,
			CheckedIn:    row.CheckedIn,
			PointsEarned: row.PointsEarned,
		})

		if row.CheckedIn {
			detail.Progress.Attended++
		}
		detail.Progress.PointsEarned += row.PointsEarned
		held, upcoming := sessionHeld(row.Status, row.StartsAt, now)
		switch {
		case held:
			detail.Progress.Held++
		case upcoming:
			detail.Progress.Upcoming++
		}
	}
	return detail, nil
}

// Catalogue is the student's rewards view: what they can afford, what they have
// already taken, and their balance. How far away a reward is, is points still
// needed; there is no per-class value, because a student in several courses
// has several, and one picked at random would lie.
type Catalogue struct {
	Balance int32
	Rewards []CatalogueReward
	// PerClassPoints is what one more attended class earns this student,
	// so a reward can say "3 more classes" instead of only points. 0 means
	// unknown or disagreeing courses: the UI then names points honestly.
	PerClassPoints int32
}

// CatalogueReward is one reward as the student's catalogue shows it. The
// service owns this shape; the store row it maps from stays in the store.
type CatalogueReward struct {
	ID                int64
	Name              string
	Description       string
	ImageURL          string
	Points            int32
	EndsOn            time.Time
	Redeemed          bool
	InsufficientPoint bool
}

// Rewards returns the live catalogue as one student sees it. sessionID is
// the scanned class when the catalogue was reached by QR (its campaign
// value is exact); 0 at home, where the enrolled courses must agree.
func (s *Student) Rewards(ctx context.Context, student domain.Student, sessionID int64) (Catalogue, error) {
	rows, err := s.rewards.RewardsForStudent(ctx, student.ID, s.now())
	if err != nil {
		return Catalogue{}, errs.Internal(err)
	}

	// Balance arrives on student from Capability.Resolve (see Home);
	// RewardsForStudent reads the same row, so a second query would only
	// agree with the first.
	rewards := make([]CatalogueReward, 0, len(rows))
	for _, r := range rows {
		rewards = append(rewards, CatalogueReward{
			ID: r.ID, Name: r.Name, Description: r.Description, ImageURL: r.ImageURL,
			Points: r.Points, EndsOn: r.EndsOn, Redeemed: r.Redeemed,
			InsufficientPoint: r.InsufficientPoint,
		})
	}
	var perClass int32
	if sessionID > 0 {
		perClass, err = s.attend.SessionPoints(ctx, sessionID)
	} else {
		perClass, err = s.students.ClassPoints(ctx, student.ID)
	}
	if err != nil {
		return Catalogue{}, errs.Internal(err)
	}
	return Catalogue{Balance: student.Balance, Rewards: rewards, PerClassPoints: perClass}, nil
}

// Cancel reverses a redemption that has not been delivered, and refunds the
// points by correcting the spend row rather than deleting it.
func (s *Student) Cancel(ctx context.Context, student domain.Student, redemptionID int64) (int32, error) {
	res, err := s.ledger.Refund(ctx, student.ID, redemptionID)
	if err != nil {
		return 0, err
	}
	return res.Balance, nil
}

// Profile is the student's own page: their identity, balance and what they have
// taken. The month control is the same six the staff ledger shows.
type Profile struct {
	Student domain.Student
	Months  []string
	Month   string
	Entries []domain.LedgerEntry
	Bag     []BagRowView

	// You is this student's own state for the class the session points at. It
	// is what a reload reads, and what a duplicate scan answers with, so the
	// arrival is restored rather than lost and a second scan is not a thinner
	// screen. Nil when no class session was resolved for this read.
	You *SessionState
}

// BagRowView is one redemption as the student's bag shows it. The service
// owns this shape; the store row it maps from stays in the store.
type BagRowView struct {
	ID             int64
	StudentID      uuid.UUID
	WCode          string
	FullName       string
	RewardID       int64
	RewardName     string
	RewardImageURL string
	Points         int32
	Status         domain.RedemptionStatus
	Reason         string
	CreatedAt      time.Time
	ResolvedAt     *time.Time
	ResolvedBy     string
}

// SessionState is this student in this class.
type SessionState struct {
	ScanPoints   *int32     `json:"scan_points,omitempty"`
	ScanReason   string     `json:"scan_reason,omitempty"`
	SessionID    int64      `json:"session_id"`
	SessionName  string     `json:"session_name"`
	CourseID     int64      `json:"course_id"`
	CourseName   string     `json:"course_name"`
	CheckedIn    bool       `json:"checked_in"`
	CheckedInAt  *time.Time `json:"checked_in_at,omitempty"`
	Source       string     `json:"source,omitempty"`
	PointsEarned int32      `json:"points_earned"`
}

// Me returns the student's own profile. session is the class the scan token
// pointed at, already resolved by the Capability module (nil for the signed-in
// bag, which belongs to the student, not to a code a teacher projected).
func (s *Student) Me(ctx context.Context, student domain.Student, month string, session *domain.Session) (Profile, error) {
	// The month's entries and the bag are independent reads; fetching them
	// concurrently halves this profile's serial latency when the database
	// is not next door. Each error var is written by one goroutine and read
	// after Wait, so no lock is needed. Points owns the month window: the
	// month string goes through verbatim and its errors come back as-is
	// (an invalid month stays a field validation, never a 500).
	var monthEntries MonthEntries
	var bagRows []store.RedemptionRow
	var entriesErr, bagErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		monthEntries, entriesErr = s.points.EntriesForMonth(ctx, student.ID, month)
	}()
	go func() {
		defer wg.Done()
		bagRows, bagErr = s.rewards.MyBag(ctx, student.ID)
	}()
	wg.Wait()
	if entriesErr != nil {
		return Profile{}, entriesErr
	}
	if bagErr != nil {
		return Profile{}, errs.Internal(bagErr)
	}
	bag := make([]BagRowView, 0, len(bagRows))
	for _, r := range bagRows {
		bag = append(bag, BagRowView{
			ID: r.ID, StudentID: r.StudentID, WCode: r.WCode, FullName: r.FullName,
			RewardID: r.RewardID, RewardName: r.RewardName, RewardImageURL: r.RewardImageURL, Points: r.Points,
			Status: r.Status, Reason: r.Reason, CreatedAt: r.CreatedAt,
			ResolvedAt: r.ResolvedAt, ResolvedBy: r.ResolvedBy,
		})
	}

	// Balance arrives on student from Capability.Resolve (see Home).

	you, err := s.ScanState(ctx, student, session)
	if err != nil {
		return Profile{}, err
	}
	return Profile{Student: student, Months: monthEntries.Months, Month: monthEntries.Month, Entries: monthEntries.Entries, Bag: bag, You: you}, nil
}

// The preview is advisory. RecordScan rechecks enrolment and the award
// under lock; a refused award does not prevent recording attendance.
func scanPreview(session domain.Session, enrolled bool, awarded, count int32) (int32, string) {
	if !enrolled {
		return 0, "NOT_ENROLLED"
	}
	if !automaticScanAward(session.Campaign) {
		return 0, ""
	}
	decision := domain.EvaluateAward(domain.AwardRequest{
		Session: session, Points: session.Campaign.Points,
		AlreadyAwardedThisSession: awarded, AlreadyAwardedFromCampaign: count,
		// The preview only runs for an already-proven, allowed-in student;
		// enrolment is judged above, and the scan write path rechecks the
		// account fact inside its transaction.
		AccountBlocked: false,
	})
	if !decision.Allowed {
		return 0, decision.Code
	}
	return session.Campaign.Points, ""
}

// ScanState avoids loading account history for a classroom-only session.
func (s *Student) ScanState(ctx context.Context, student domain.Student, session *domain.Session) (*SessionState, error) {
	var you *SessionState
	if session != nil {
		row, serr := s.attend.SessionState(ctx, *session, student.ID)
		if serr != nil {
			return nil, errs.Internal(serr)
		}
		you = &SessionState{
			SessionID:   session.ID,
			SessionName: session.Name,
			CourseID:    session.CourseID,
			CourseName:  session.CourseName,
			CheckedIn:   row.CheckedIn, CheckedInAt: row.At, Source: row.Source, PointsEarned: row.Earned,
		}
		if !row.CheckedIn {
			points, reason := scanPreview(*session, row.Enrolled, row.Awarded, row.Automatic)
			you.ScanPoints, you.ScanReason = &points, reason
		}
	}

	return you, nil
}
